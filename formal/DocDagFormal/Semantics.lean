namespace DocDagFormal

/-- Runtime attribute value matching `model.Node.Attr` and `model.Node.AttrList`. -/
inductive AttrVal where
  | scalar (s : String)
  | list (xs : List String)
  deriving Repr, DecidableEq

/-- A document maps each attribute key to an optional scalar or list value. -/
abbrev Env := String → Option AttrVal

/-- Key-level invariants assumed by `internal/lint/domain.go` (`keyShape` + `domainForKinds`). -/
structure KeyShape where
  scalar : Bool := false
  neverEmpty : Bool := false
  domain : Option (List String) := none
  deriving Repr, DecidableEq

abbrev KeyShapes := String → KeyShape

/-- Attribute literals of DocDag's closed DNF vocabulary (`internal/lint/dnf.go`).
    Only `subset_of` retains an explicit negated form because `eq`/`not` and
    `contains`/`not_contains` are closed under negation within the vocabulary. -/
inductive Atom where
  | eq (k v : String)
  | neq (k v : String)
  | contains (k v : String)
  | notContains (k v : String)
  | subsetOf (k : String) (vs : List String)
  | notSubsetOf (k : String) (vs : List String)
  deriving Repr, DecidableEq

/-- ASCII lower-casing; matches Go `strings.EqualFold` on ASCII inputs. -/
def asciiLowerChar (c : Char) : Char :=
  let n := c.toNat
  if 65 ≤ n && n ≤ 90 then Char.ofNat (n + 32) else c

def foldASCII (s : String) : String :=
  s.map asciiLowerChar

def foldEq (a b : String) : Bool :=
  foldASCII a == foldASCII b

def containsFold (vs : List String) (x : String) : Bool :=
  vs.any (fun v => foldEq v x)

def subsetFold (sub super : List String) : Bool :=
  sub.all (fun v => containsFold super v)

def disjointFold (a b : List String) : Bool :=
  !(a.any (fun x => containsFold b x))

def intersectFold (a b : List String) : List String :=
  a.filter (fun x => containsFold b x)

/-- Subset evaluation shared by `subsetOf` and `notSubsetOf` so `evalAtom`
    remains non-recursive. -/
@[simp] def evalSubsetOf (env : Env) (k : String) (vs : List String) : Bool :=
  match env k with
  | some (.scalar s) => containsFold vs s
  | some (.list xs) => xs.all (fun x => containsFold vs x)
  | none => false

/-- Denotational semantics mirroring `internal/graph/check.go` (`matchAttr`)
    and `model/model.go` (`Node.Attr` / `Node.AttrList`). -/
def evalAtom (env : Env) : Atom → Bool
  | .eq k v =>
    match env k with
    | some (.scalar s) => foldEq s v
    | _ => false
  | .neq k v =>
    match env k with
    | some (.scalar s) => !foldEq s v
    | _ => true
  | .contains k v =>
    match env k with
    | some (.scalar s) => foldEq s v
    | some (.list xs) => containsFold xs v
    | none => false
  | .notContains k v =>
    match env k with
    | some (.scalar s) => !foldEq s v
    | some (.list xs) => !containsFold xs v
    | none => true
  | .subsetOf k vs =>
    evalSubsetOf env k vs
  | .notSubsetOf k vs =>
    !(evalSubsetOf env k vs)

def evalConj (env : Env) (cs : List Atom) : Bool :=
  cs.all (evalAtom env)

/-- Validity of one attribute value against its declared `KeyShape`.
    Absence is always permitted because `keyShape` does not assume `required`. -/
def respectsVal (shape : KeyShape) : Option AttrVal → Prop
  | none => True
  | some (.scalar s) =>
    match shape.domain with
    | none => True
    | some dom => containsFold dom s = true
  | some (.list xs) =>
    shape.scalar = false ∧
    (shape.neverEmpty = true → xs ≠ []) ∧
    match shape.domain with
    | none => True
    | some dom => ∀ x ∈ xs, containsFold dom x = true

def Respects (shapes : KeyShapes) (env : Env) : Prop :=
  ∀ k, respectsVal (shapes k) (env k)

/-- Decidable check mirroring `respectsVal` for vector self-validation. -/
def respectsValBool (shape : KeyShape) : Option AttrVal → Bool
  | none => true
  | some (.scalar s) =>
    match shape.domain with
    | none => true
    | some dom => containsFold dom s
  | some (.list xs) =>
    !shape.scalar &&
    (!shape.neverEmpty || !xs.isEmpty) &&
    match shape.domain with
    | none => true
    | some dom => xs.all (fun x => containsFold dom x)

end DocDagFormal

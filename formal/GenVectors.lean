import DocDagFormal

open DocDagFormal

namespace GenVectors

structure NamedShape where
  key : String
  shape : KeyShape

structure NamedAttr where
  key : String
  val : AttrVal

structure EnvCase where
  name : String
  attrs : List NamedAttr

structure VectorSpec where
  name : String
  keyShapes : List NamedShape
  conjunct : List Atom
  envs : List EnvCase

def shapesOf (xs : List NamedShape) : KeyShapes :=
  fun k =>
    match xs.find? (fun s => s.key == k) with
    | some ns => ns.shape
    | none => {}

def envOf (xs : List NamedAttr) : Env :=
  fun k =>
    match xs.find? (fun a => a.key == k) with
    | some na => some na.val
    | none => none

def isASCII (s : String) : Bool :=
  s.foldl (fun ok c => ok && c.toNat < 128) true

def atomASCII : Atom → Bool
  | .eq k v | .neq k v | .contains k v | .notContains k v => isASCII k && isASCII v
  | .subsetOf k vs | .notSubsetOf k vs => isASCII k && vs.all isASCII

def attrASCII (a : NamedAttr) : Bool :=
  isASCII a.key &&
    match a.val with
    | .scalar s => isASCII s
    | .list xs => xs.all isASCII

def shapeASCII (ns : NamedShape) : Bool :=
  isASCII ns.key &&
    match ns.shape.domain with
    | none => true
    | some dom => dom.all isASCII

def validateVector (v : VectorSpec) : Except String Unit := do
  if !isASCII v.name then
    throw s!"non-ASCII vector name: {v.name}"
  if !v.keyShapes.all shapeASCII then
    throw s!"non-ASCII key_shapes in {v.name}"
  if !v.conjunct.all atomASCII then
    throw s!"non-ASCII conjunct in {v.name}"
  for ns in v.keyShapes do
    -- Go's keyShape always marks scalar keys as neverEmpty, and closed domains are non-empty.
    if ns.shape.scalar && !ns.shape.neverEmpty then
      throw s!"scalar key {ns.key} in {v.name} must have neverEmpty=true"
    match ns.shape.domain with
    | some [] => throw s!"empty closed domain on {ns.key} in {v.name}"
    | _ => pure ()
  let shapes := shapesOf v.keyShapes
  let unsat := isUnsat shapes v.conjunct
  for ec in v.envs do
    if !isASCII ec.name || !ec.attrs.all attrASCII then
      throw s!"non-ASCII env {ec.name} in {v.name}"
    let env := envOf ec.attrs
    for ns in v.keyShapes do
      if !respectsValBool (shapes ns.key) (env ns.key) then
        throw s!"env {ec.name} violates key shape {ns.key} in {v.name}"
    for na in ec.attrs do
      if !respectsValBool (shapes na.key) (env na.key) then
        throw s!"env {ec.name} violates key shape {na.key} in {v.name}"
    if unsat && evalConj env v.conjunct then
      throw s!"soundness violation in {v.name}/{ec.name}"

def jsonEscape (s : String) : String :=
  s.foldl (fun acc c =>
    match c with
    | '"'  => acc ++ "\\\""
    | '\\' => acc ++ "\\\\"
    | '\n' => acc ++ "\\n"
    | '\r' => acc ++ "\\r"
    | '\t' => acc ++ "\\t"
    | _    => acc.push c) ""

def jsonStr (s : String) : String :=
  "\"" ++ jsonEscape s ++ "\""

def jsonBool (b : Bool) : String :=
  if b then "true" else "false"

def jsonStrList (xs : List String) : String :=
  "[" ++ String.intercalate ", " (xs.map jsonStr) ++ "]"

def jsonDomain : Option (List String) → String
  | none => "null"
  | some dom => jsonStrList dom

def jsonKeyShape (ns : NamedShape) : String :=
  "{\"key\": " ++ jsonStr ns.key ++
    ", \"scalar\": " ++ jsonBool ns.shape.scalar ++
    ", \"never_empty\": " ++ jsonBool ns.shape.neverEmpty ++
    ", \"domain\": " ++ jsonDomain ns.shape.domain ++ "}"

def jsonAtom : Atom → String
  | .eq k v =>
    "{\"op\": \"eq\", \"key\": " ++ jsonStr k ++ ", \"value\": " ++ jsonStr v ++ "}"
  | .neq k v =>
    "{\"op\": \"not\", \"key\": " ++ jsonStr k ++ ", \"value\": " ++ jsonStr v ++ "}"
  | .contains k v =>
    "{\"op\": \"contains\", \"key\": " ++ jsonStr k ++ ", \"value\": " ++ jsonStr v ++ "}"
  | .notContains k v =>
    "{\"op\": \"not_contains\", \"key\": " ++ jsonStr k ++ ", \"value\": " ++ jsonStr v ++ "}"
  | .subsetOf k vs =>
    "{\"op\": \"subset_of\", \"key\": " ++ jsonStr k ++ ", \"values\": " ++ jsonStrList vs ++ "}"
  | .notSubsetOf k vs =>
    "{\"op\": \"not_subset_of\", \"key\": " ++ jsonStr k ++ ", \"values\": " ++ jsonStrList vs ++ "}"

def jsonAttr (na : NamedAttr) : String :=
  match na.val with
  | .scalar s =>
    "{\"key\": " ++ jsonStr na.key ++ ", \"kind\": \"scalar\", \"scalar\": " ++ jsonStr s ++ "}"
  | .list xs =>
    "{\"key\": " ++ jsonStr na.key ++ ", \"kind\": \"list\", \"list\": " ++ jsonStrList xs ++ "}"

def jsonArray (indent : String) (items : List String) : String :=
  if items.isEmpty then
    "[]"
  else
    let inner := indent ++ "  "
    "[\n" ++ String.intercalate ",\n" (items.map (fun s => inner ++ s)) ++ "\n" ++ indent ++ "]"

def jsonEnvCase (conj : List Atom) (ec : EnvCase) : String :=
  let matched := evalConj (envOf ec.attrs) conj
  let attrsJson := jsonArray "          " (ec.attrs.map jsonAttr)
  "{\n" ++
  "          \"name\": " ++ jsonStr ec.name ++ ",\n" ++
  "          \"attrs\": " ++ attrsJson ++ ",\n" ++
  "          \"expected_match\": " ++ jsonBool matched ++ "\n" ++
  "        }"

def jsonVector (v : VectorSpec) : String :=
  let unsat := isUnsat (shapesOf v.keyShapes) v.conjunct
  let shapesJson := jsonArray "      " (v.keyShapes.map jsonKeyShape)
  let conjJson := jsonArray "      " (v.conjunct.map jsonAtom)
  let envsJson := jsonArray "      " (v.envs.map (jsonEnvCase v.conjunct))
  "{\n" ++
  "      \"name\": " ++ jsonStr v.name ++ ",\n" ++
  "      \"key_shapes\": " ++ shapesJson ++ ",\n" ++
  "      \"conjunct\": " ++ conjJson ++ ",\n" ++
  "      \"expected_unsat\": " ++ jsonBool unsat ++ ",\n" ++
  "      \"environments\": " ++ envsJson ++ "\n" ++
  "    }"

private def scalarOpen : KeyShape :=
  { scalar := true, neverEmpty := true, domain := none }

private def scalarClosed (dom : List String) : KeyShape :=
  { scalar := true, neverEmpty := true, domain := some dom }

private def listOpen (neverEmpty : Bool) : KeyShape :=
  { scalar := false, neverEmpty := neverEmpty, domain := none }

private def listClosed (neverEmpty : Bool) (dom : List String) : KeyShape :=
  { scalar := false, neverEmpty := neverEmpty, domain := some dom }

private def sc (k v : String) : NamedAttr := ⟨k, .scalar v⟩
private def ls (k : String) (vs : List String) : NamedAttr := ⟨k, .list vs⟩

def vectors : List VectorSpec := [
  -- Single-atom runtime semantics (scalar vs list vs empty list vs missing, case folding)
  { name := "single_eq_open"
    keyShapes := []
    conjunct := [.eq "k" "Alpha"]
    envs := [
      ⟨"exact_scalar", [sc "k" "Alpha"]⟩,
      ⟨"lower_scalar", [sc "k" "alpha"]⟩,
      ⟨"upper_scalar", [sc "k" "ALPHA"]⟩,
      ⟨"other_scalar", [sc "k" "beta"]⟩,
      ⟨"list_treated_absent", [ls "k" ["Alpha"]]⟩,
      ⟨"empty_list", [ls "k" []]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "single_not_open"
    keyShapes := []
    conjunct := [.neq "k" "Alpha"]
    envs := [
      ⟨"exact_scalar", [sc "k" "Alpha"]⟩,
      ⟨"lower_scalar", [sc "k" "alpha"]⟩,
      ⟨"other_scalar", [sc "k" "beta"]⟩,
      ⟨"list_treated_absent", [ls "k" ["Alpha"]]⟩,
      ⟨"empty_list", [ls "k" []]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "single_contains_open"
    keyShapes := []
    conjunct := [.contains "k" "Alpha"]
    envs := [
      ⟨"exact_scalar", [sc "k" "Alpha"]⟩,
      ⟨"lower_scalar", [sc "k" "alpha"]⟩,
      ⟨"other_scalar", [sc "k" "beta"]⟩,
      ⟨"list_case_match", [ls "k" ["beta", "ALPHA"]]⟩,
      ⟨"list_no_match", [ls "k" ["beta"]]⟩,
      ⟨"empty_list", [ls "k" []]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "single_not_contains_open"
    keyShapes := []
    conjunct := [.notContains "k" "Alpha"]
    envs := [
      ⟨"exact_scalar", [sc "k" "Alpha"]⟩,
      ⟨"lower_scalar", [sc "k" "alpha"]⟩,
      ⟨"other_scalar", [sc "k" "beta"]⟩,
      ⟨"list_case_match", [ls "k" ["beta", "ALPHA"]]⟩,
      ⟨"list_no_match", [ls "k" ["beta", "gamma"]]⟩,
      ⟨"empty_list", [ls "k" []]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "single_subset_of_open"
    keyShapes := []
    conjunct := [.subsetOf "k" ["Alpha", "Beta"]]
    envs := [
      ⟨"scalar_in", [sc "k" "alpha"]⟩,
      ⟨"scalar_out", [sc "k" "gamma"]⟩,
      ⟨"list_in_case", [ls "k" ["ALPHA", "beta"]]⟩,
      ⟨"list_partial_out", [ls "k" ["alpha", "gamma"]]⟩,
      ⟨"empty_list_satisfies", [ls "k" []]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "single_not_subset_of_open"
    keyShapes := []
    conjunct := [.notSubsetOf "k" ["Alpha", "Beta"]]
    envs := [
      ⟨"scalar_in", [sc "k" "alpha"]⟩,
      ⟨"scalar_out", [sc "k" "gamma"]⟩,
      ⟨"list_in_case", [ls "k" ["ALPHA", "beta"]]⟩,
      ⟨"list_partial_out", [ls "k" ["alpha", "gamma"]]⟩,
      ⟨"empty_list", [ls "k" []]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "single_empty_subset_of_open"
    keyShapes := []
    conjunct := [.subsetOf "k" []]
    envs := [
      ⟨"empty_list", [ls "k" []]⟩,
      ⟨"list_empty_string", [ls "k" [""]]⟩,
      ⟨"scalar_empty_string", [sc "k" ""]⟩,
      ⟨"scalar_nonempty", [sc "k" "a"]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "single_empty_string_subset_open"
    keyShapes := []
    conjunct := [.subsetOf "k" [""]]
    envs := [
      ⟨"scalar_empty_string", [sc "k" ""]⟩,
      ⟨"list_empty_string", [ls "k" [""]]⟩,
      ⟨"empty_list", [ls "k" []]⟩,
      ⟨"scalar_nonempty", [sc "k" "a"]⟩,
      ⟨"missing", []⟩
    ] },

  -- eq pairwise checks (exact, case-folded, both literal orders)
  { name := "eq_eq_conflict"
    keyShapes := []
    conjunct := [.eq "tier" "gold", .eq "tier" "silver"]
    envs := [
      ⟨"gold", [sc "tier" "gold"]⟩,
      ⟨"silver", [sc "tier" "silver"]⟩,
      ⟨"list_both", [ls "tier" ["gold", "silver"]]⟩,
      ⟨"empty_list", [ls "tier" []]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "eq_eq_case_match_sat"
    keyShapes := [⟨"tier", scalarOpen⟩]
    conjunct := [.eq "tier" "Gold", .eq "tier" "gold"]
    envs := [
      ⟨"upper_scalar", [sc "tier" "GOLD"]⟩,
      ⟨"other_scalar", [sc "tier" "silver"]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "eq_not_conflict_case"
    keyShapes := []
    conjunct := [.eq "tier" "Gold", .neq "tier" "gold"]
    envs := [
      ⟨"lower", [sc "tier" "gold"]⟩,
      ⟨"upper", [sc "tier" "GOLD"]⟩,
      ⟨"other", [sc "tier" "silver"]⟩,
      ⟨"list", [ls "tier" ["gold"]]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "eq_not_distinct_sat"
    keyShapes := []
    conjunct := [.eq "tier" "Gold", .neq "tier" "silver"]
    envs := [
      ⟨"gold", [sc "tier" "gold"]⟩,
      ⟨"silver", [sc "tier" "silver"]⟩,
      ⟨"list_gold", [ls "tier" ["gold"]]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "eq_contains_conflict_eq_first"
    keyShapes := []
    conjunct := [.eq "tags" "alpha", .contains "tags" "beta"]
    envs := [
      ⟨"alpha", [sc "tags" "alpha"]⟩,
      ⟨"beta", [sc "tags" "beta"]⟩,
      ⟨"list_both", [ls "tags" ["alpha", "beta"]]⟩,
      ⟨"empty_list", [ls "tags" []]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "eq_contains_conflict_contains_first"
    keyShapes := []
    conjunct := [.contains "tags" "beta", .eq "tags" "alpha"]
    envs := [
      ⟨"alpha", [sc "tags" "alpha"]⟩,
      ⟨"beta", [sc "tags" "beta"]⟩,
      ⟨"list_both", [ls "tags" ["alpha", "beta"]]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "eq_contains_case_match_sat"
    keyShapes := []
    conjunct := [.contains "tags" "Alpha", .eq "tags" "alpha"]
    envs := [
      ⟨"upper_scalar", [sc "tags" "ALPHA"]⟩,
      ⟨"list_alpha", [ls "tags" ["alpha"]]⟩,
      ⟨"other_scalar", [sc "tags" "beta"]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "eq_not_contains_conflict_case"
    keyShapes := []
    conjunct := [.eq "tags" "Alpha", .notContains "tags" "alpha"]
    envs := [
      ⟨"scalar_alpha", [sc "tags" "alpha"]⟩,
      ⟨"scalar_beta", [sc "tags" "beta"]⟩,
      ⟨"list_alpha", [ls "tags" ["alpha"]]⟩,
      ⟨"empty_list", [ls "tags" []]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "eq_not_contains_distinct_sat"
    keyShapes := []
    conjunct := [.eq "tags" "Alpha", .notContains "tags" "beta"]
    envs := [
      ⟨"scalar_alpha", [sc "tags" "alpha"]⟩,
      ⟨"scalar_beta", [sc "tags" "beta"]⟩,
      ⟨"list_alpha", [ls "tags" ["alpha"]]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "eq_subset_conflict"
    keyShapes := []
    conjunct := [.eq "tags" "alpha", .subsetOf "tags" ["beta", "gamma"]]
    envs := [
      ⟨"scalar_alpha", [sc "tags" "alpha"]⟩,
      ⟨"scalar_beta", [sc "tags" "beta"]⟩,
      ⟨"list_alpha", [ls "tags" ["alpha"]]⟩,
      ⟨"empty_list", [ls "tags" []]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "eq_empty_string_empty_subset_conflict"
    keyShapes := []
    conjunct := [.eq "tags" "", .subsetOf "tags" []]
    envs := [
      ⟨"scalar_empty", [sc "tags" ""]⟩,
      ⟨"list_empty_str", [ls "tags" [""]]⟩,
      ⟨"empty_list", [ls "tags" []]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "eq_subset_case_match_sat"
    keyShapes := []
    conjunct := [.eq "tags" "Alpha", .subsetOf "tags" ["alpha", "beta"]]
    envs := [
      ⟨"upper_scalar", [sc "tags" "ALPHA"]⟩,
      ⟨"scalar_beta", [sc "tags" "beta"]⟩,
      ⟨"list_alpha", [ls "tags" ["alpha"]]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "eq_not_subset_conflict_case"
    keyShapes := []
    conjunct := [.eq "tags" "Alpha", .notSubsetOf "tags" ["alpha", "beta"]]
    envs := [
      ⟨"scalar_alpha", [sc "tags" "alpha"]⟩,
      ⟨"scalar_gamma", [sc "tags" "gamma"]⟩,
      ⟨"list_mixed", [ls "tags" ["alpha", "gamma"]]⟩,
      ⟨"empty_list", [ls "tags" []]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "eq_not_subset_outside_sat"
    keyShapes := []
    conjunct := [.eq "tags" "gamma", .notSubsetOf "tags" ["alpha", "beta"]]
    envs := [
      ⟨"scalar_gamma", [sc "tags" "gamma"]⟩,
      ⟨"scalar_alpha", [sc "tags" "alpha"]⟩,
      ⟨"list_gamma", [ls "tags" ["gamma"]]⟩,
      ⟨"missing", []⟩
    ] },

  -- contains pairwise checks (scalar vs list shapes)
  { name := "contains_not_contains_conflict_case"
    keyShapes := []
    conjunct := [.contains "tags" "Alpha", .notContains "tags" "alpha"]
    envs := [
      ⟨"scalar_alpha", [sc "tags" "alpha"]⟩,
      ⟨"scalar_beta", [sc "tags" "beta"]⟩,
      ⟨"list_upper", [ls "tags" ["ALPHA"]]⟩,
      ⟨"list_beta", [ls "tags" ["beta"]]⟩,
      ⟨"empty_list", [ls "tags" []]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "contains_not_contains_distinct_sat"
    keyShapes := []
    conjunct := [.contains "tags" "Alpha", .notContains "tags" "beta"]
    envs := [
      ⟨"scalar_alpha", [sc "tags" "alpha"]⟩,
      ⟨"list_ok", [ls "tags" ["alpha", "gamma"]]⟩,
      ⟨"list_both", [ls "tags" ["alpha", "beta"]]⟩,
      ⟨"empty_list", [ls "tags" []]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "contains_subset_conflict"
    keyShapes := []
    conjunct := [.contains "tags" "alpha", .subsetOf "tags" ["beta", "gamma"]]
    envs := [
      ⟨"scalar_alpha", [sc "tags" "alpha"]⟩,
      ⟨"list_both", [ls "tags" ["alpha", "beta"]]⟩,
      ⟨"list_beta", [ls "tags" ["beta"]]⟩,
      ⟨"empty_list", [ls "tags" []]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "contains_empty_string_empty_subset_conflict"
    keyShapes := []
    conjunct := [.contains "tags" "", .subsetOf "tags" []]
    envs := [
      ⟨"scalar_empty", [sc "tags" ""]⟩,
      ⟨"list_empty_str", [ls "tags" [""]]⟩,
      ⟨"empty_list", [ls "tags" []]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "contains_subset_case_match_sat"
    keyShapes := []
    conjunct := [.contains "tags" "Alpha", .subsetOf "tags" ["alpha", "beta"]]
    envs := [
      ⟨"scalar_alpha", [sc "tags" "alpha"]⟩,
      ⟨"list_case_ok", [ls "tags" ["ALPHA", "beta"]]⟩,
      ⟨"list_beta", [ls "tags" ["beta"]]⟩,
      ⟨"empty_list", [ls "tags" []]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "contains_contains_scalar_conflict"
    keyShapes := [⟨"owner", scalarOpen⟩]
    conjunct := [.contains "owner" "alice", .contains "owner" "bob"]
    envs := [
      ⟨"alice", [sc "owner" "alice"]⟩,
      ⟨"bob", [sc "owner" "bob"]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "contains_contains_scalar_case_match_sat"
    keyShapes := [⟨"owner", scalarOpen⟩]
    conjunct := [.contains "owner" "Alice", .contains "owner" "alice"]
    envs := [
      ⟨"upper", [sc "owner" "ALICE"]⟩,
      ⟨"bob", [sc "owner" "bob"]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "contains_contains_nonempty_list_sat"
    keyShapes := [⟨"tags", listOpen true⟩]
    conjunct := [.contains "tags" "a", .contains "tags" "b"]
    envs := [
      ⟨"list_both", [ls "tags" ["a", "b"]]⟩,
      ⟨"list_a", [ls "tags" ["a"]]⟩,
      ⟨"scalar_a", [sc "tags" "a"]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "contains_not_scalar_conflict_case"
    keyShapes := [⟨"owner", scalarOpen⟩]
    conjunct := [.contains "owner" "Alice", .neq "owner" "alice"]
    envs := [
      ⟨"lower", [sc "owner" "alice"]⟩,
      ⟨"upper", [sc "owner" "ALICE"]⟩,
      ⟨"bob", [sc "owner" "bob"]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "contains_not_nonempty_list_sat"
    keyShapes := [⟨"tags", listOpen true⟩]
    conjunct := [.contains "tags" "a", .neq "tags" "a"]
    envs := [
      ⟨"list_a_satisfies_both", [ls "tags" ["a"]]⟩,
      ⟨"list_ab_satisfies_both", [ls "tags" ["a", "b"]]⟩,
      ⟨"scalar_a_fails_not", [sc "tags" "a"]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "contains_not_subset_scalar_conflict_case"
    keyShapes := [⟨"owner", scalarOpen⟩]
    conjunct := [.contains "owner" "Alice", .notSubsetOf "owner" ["alice", "bob"]]
    envs := [
      ⟨"alice", [sc "owner" "alice"]⟩,
      ⟨"bob", [sc "owner" "bob"]⟩,
      ⟨"carol", [sc "owner" "carol"]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "contains_not_subset_list_sat"
    keyShapes := [⟨"tags", listClosed true ["a", "b"]⟩]
    conjunct := [.contains "tags" "a", .notSubsetOf "tags" ["a"]]
    envs := [
      ⟨"list_ab_witness", [ls "tags" ["a", "b"]]⟩,
      ⟨"list_a_fails", [ls "tags" ["a"]]⟩,
      ⟨"scalar_a_fails", [sc "tags" "a"]⟩,
      ⟨"missing", []⟩
    ] },

  -- subset_of pairwise and empty-list boundary checks
  { name := "subset_not_subset_equal_case_conflict"
    keyShapes := []
    conjunct := [.subsetOf "tags" ["Alpha", "Beta"], .notSubsetOf "tags" ["beta", "alpha"]]
    envs := [
      ⟨"scalar_alpha", [sc "tags" "alpha"]⟩,
      ⟨"list_both", [ls "tags" ["alpha", "beta"]]⟩,
      ⟨"empty_list", [ls "tags" []]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "subset_not_subset_strict_conflict"
    keyShapes := []
    conjunct := [.subsetOf "tags" ["alpha"], .notSubsetOf "tags" ["ALPHA", "beta"]]
    envs := [
      ⟨"scalar_alpha", [sc "tags" "alpha"]⟩,
      ⟨"list_alpha", [ls "tags" ["alpha"]]⟩,
      ⟨"list_beta", [ls "tags" ["beta"]]⟩,
      ⟨"empty_list", [ls "tags" []]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "subset_not_subset_superset_sat"
    keyShapes := []
    conjunct := [.subsetOf "tags" ["alpha", "beta"], .notSubsetOf "tags" ["alpha"]]
    envs := [
      ⟨"scalar_beta", [sc "tags" "beta"]⟩,
      ⟨"list_both", [ls "tags" ["alpha", "beta"]]⟩,
      ⟨"list_alpha", [ls "tags" ["alpha"]]⟩,
      ⟨"empty_list", [ls "tags" []]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "disjoint_subset_emptyable_list_sat"
    keyShapes := [⟨"tags", listClosed false ["a", "b"]⟩]
    conjunct := [.subsetOf "tags" ["a"], .subsetOf "tags" ["b"]]
    envs := [
      ⟨"empty_list_witness", [ls "tags" []]⟩,
      ⟨"list_a", [ls "tags" ["a"]]⟩,
      ⟨"list_b", [ls "tags" ["b"]]⟩,
      ⟨"scalar_a", [sc "tags" "a"]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "disjoint_subset_scalar_conflict"
    keyShapes := [⟨"level", scalarOpen⟩]
    conjunct := [.subsetOf "level" ["low"], .subsetOf "level" ["high"]]
    envs := [
      ⟨"low", [sc "level" "low"]⟩,
      ⟨"high", [sc "level" "high"]⟩,
      ⟨"mid", [sc "level" "mid"]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "disjoint_subset_nonempty_list_conflict"
    keyShapes := [⟨"tags", listOpen true⟩]
    conjunct := [.subsetOf "tags" ["a"], .subsetOf "tags" ["b"]]
    envs := [
      ⟨"list_a", [ls "tags" ["a"]]⟩,
      ⟨"list_b", [ls "tags" ["b"]]⟩,
      ⟨"list_ab", [ls "tags" ["a", "b"]]⟩,
      ⟨"scalar_a", [sc "tags" "a"]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "overlapping_subset_case_nonempty_sat"
    keyShapes := [⟨"tags", listOpen true⟩]
    conjunct := [.subsetOf "tags" ["Alpha", "beta"], .subsetOf "tags" ["alpha", "gamma"]]
    envs := [
      ⟨"list_upper_alpha", [ls "tags" ["ALPHA"]]⟩,
      ⟨"scalar_alpha", [sc "tags" "alpha"]⟩,
      ⟨"list_beta", [ls "tags" ["beta"]]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "subset_intersection_outside_domain_scalar_conflict"
    keyShapes := [⟨"level", scalarClosed ["low", "high"]⟩]
    conjunct := [.subsetOf "level" ["low", "ghost"], .subsetOf "level" ["high", "GHOST"]]
    envs := [
      ⟨"low", [sc "level" "low"]⟩,
      ⟨"high", [sc "level" "high"]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "subset_intersection_outside_domain_nonempty_list_conflict"
    keyShapes := [⟨"tags", listClosed true ["a", "b"]⟩]
    conjunct := [.subsetOf "tags" ["a", "ghost"], .subsetOf "tags" ["b", "GHOST"]]
    envs := [
      ⟨"list_a", [ls "tags" ["a"]]⟩,
      ⟨"list_b", [ls "tags" ["b"]]⟩,
      ⟨"list_ab", [ls "tags" ["a", "b"]]⟩,
      ⟨"scalar_a", [sc "tags" "a"]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "subset_intersection_outside_domain_emptyable_list_sat"
    keyShapes := [⟨"tags", listClosed false ["a", "b"]⟩]
    conjunct := [.subsetOf "tags" ["a", "ghost"], .subsetOf "tags" ["b", "GHOST"]]
    envs := [
      ⟨"empty_list_witness", [ls "tags" []]⟩,
      ⟨"list_a", [ls "tags" ["a"]]⟩,
      ⟨"list_b", [ls "tags" ["b"]]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "subset_intersection_inside_domain_case_sat"
    keyShapes := [⟨"level", scalarClosed ["low", "high"]⟩]
    conjunct := [.subsetOf "level" ["Low", "ghost"], .subsetOf "level" ["low", "high"]]
    envs := [
      ⟨"low", [sc "level" "low"]⟩,
      ⟨"upper_low", [sc "level" "LOW"]⟩,
      ⟨"high", [sc "level" "high"]⟩,
      ⟨"missing", []⟩
    ] },

  -- Unary closed-domain and empty subset_of checks
  { name := "eq_outside_closed_domain_scalar_conflict"
    keyShapes := [⟨"level", scalarClosed ["low", "high"]⟩]
    conjunct := [.eq "level" "extreme"]
    envs := [
      ⟨"low", [sc "level" "low"]⟩,
      ⟨"high", [sc "level" "high"]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "eq_inside_closed_domain_case_sat"
    keyShapes := [⟨"level", scalarClosed ["low", "high"]⟩]
    conjunct := [.eq "level" "LOW"]
    envs := [
      ⟨"low", [sc "level" "low"]⟩,
      ⟨"high", [sc "level" "high"]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "contains_outside_closed_domain_emptyable_list_conflict"
    keyShapes := [⟨"tags", listClosed false ["a", "b"]⟩]
    conjunct := [.contains "tags" "c"]
    envs := [
      ⟨"empty_list", [ls "tags" []]⟩,
      ⟨"list_a", [ls "tags" ["a"]]⟩,
      ⟨"list_ab", [ls "tags" ["a", "b"]]⟩,
      ⟨"scalar_a", [sc "tags" "a"]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "contains_inside_closed_domain_case_sat"
    keyShapes := [⟨"tags", listClosed false ["a", "b"]⟩]
    conjunct := [.contains "tags" "A"]
    envs := [
      ⟨"list_ab", [ls "tags" ["a", "b"]]⟩,
      ⟨"scalar_a", [sc "tags" "a"]⟩,
      ⟨"empty_list", [ls "tags" []]⟩,
      ⟨"list_b", [ls "tags" ["b"]]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "empty_subset_scalar_conflict"
    keyShapes := [⟨"owner", scalarOpen⟩]
    conjunct := [.subsetOf "owner" []]
    envs := [
      ⟨"alice", [sc "owner" "alice"]⟩,
      ⟨"empty_string", [sc "owner" ""]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "empty_subset_nonempty_list_conflict"
    keyShapes := [⟨"tags", listOpen true⟩]
    conjunct := [.subsetOf "tags" []]
    envs := [
      ⟨"list_a", [ls "tags" ["a"]]⟩,
      ⟨"list_empty_str", [ls "tags" [""]]⟩,
      ⟨"scalar_a", [sc "tags" "a"]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "empty_subset_emptyable_list_closed_domain_sat"
    keyShapes := [⟨"tags", listClosed false ["a", "b"]⟩]
    conjunct := [.subsetOf "tags" []]
    envs := [
      ⟨"empty_list_witness", [ls "tags" []]⟩,
      ⟨"list_a", [ls "tags" ["a"]]⟩,
      ⟨"scalar_a", [sc "tags" "a"]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "subset_disjoint_closed_domain_scalar_conflict"
    keyShapes := [⟨"level", scalarClosed ["low", "high"]⟩]
    conjunct := [.subsetOf "level" ["extreme"]]
    envs := [
      ⟨"low", [sc "level" "low"]⟩,
      ⟨"high", [sc "level" "high"]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "subset_disjoint_closed_domain_nonempty_list_conflict"
    keyShapes := [⟨"tags", listClosed true ["a", "b"]⟩]
    conjunct := [.subsetOf "tags" ["c", "d"]]
    envs := [
      ⟨"list_a", [ls "tags" ["a"]]⟩,
      ⟨"list_ab", [ls "tags" ["a", "b"]]⟩,
      ⟨"scalar_b", [sc "tags" "b"]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "subset_disjoint_closed_domain_emptyable_list_sat"
    keyShapes := [⟨"tags", listClosed false ["a", "b"]⟩]
    conjunct := [.subsetOf "tags" ["c", "d"]]
    envs := [
      ⟨"empty_list_witness", [ls "tags" []]⟩,
      ⟨"list_a", [ls "tags" ["a"]]⟩,
      ⟨"scalar_a", [sc "tags" "a"]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "subset_overlaps_closed_domain_case_sat"
    keyShapes := [⟨"tags", listClosed true ["a", "b"]⟩]
    conjunct := [.subsetOf "tags" ["A", "c"]]
    envs := [
      ⟨"list_a", [ls "tags" ["a"]]⟩,
      ⟨"scalar_a", [sc "tags" "a"]⟩,
      ⟨"list_ab", [ls "tags" ["a", "b"]]⟩,
      ⟨"missing", []⟩
    ] },

  -- Multi-key conjuncts and comma-delimited subset item edge cases
  { name := "multi_key_independent_sat"
    keyShapes := [⟨"tier", scalarClosed ["gold", "silver"]⟩]
    conjunct := [.eq "tier" "gold", .contains "tags" "sec", .neq "tier" "silver", .notContains "tags" "draft"]
    envs := [
      ⟨"both_match_case", [sc "tier" "GOLD", ls "tags" ["SEC", "ops"]]⟩,
      ⟨"blocked_by_not_contains", [sc "tier" "gold", ls "tags" ["sec", "draft"]]⟩,
      ⟨"wrong_tier", [sc "tier" "silver", ls "tags" ["sec"]]⟩,
      ⟨"missing_tags", [sc "tier" "gold"]⟩,
      ⟨"missing_all", []⟩
    ] },
  { name := "multi_key_one_key_unsat"
    keyShapes := [⟨"tier", scalarOpen⟩]
    conjunct := [.eq "tier" "gold", .contains "tags" "sec", .subsetOf "tags" ["ops"]]
    envs := [
      ⟨"gold_sec", [sc "tier" "gold", ls "tags" ["sec"]]⟩,
      ⟨"gold_ops", [sc "tier" "gold", ls "tags" ["ops"]]⟩,
      ⟨"gold_empty", [sc "tier" "gold", ls "tags" []]⟩,
      ⟨"missing_all", []⟩
    ] },
  { name := "multi_key_same_value_different_keys_sat"
    keyShapes := []
    conjunct := [.eq "a" "x", .neq "b" "x"]
    envs := [
      ⟨"distinct_scalars", [sc "a" "x", sc "b" "y"]⟩,
      ⟨"b_missing", [sc "a" "x"]⟩,
      ⟨"b_matches_case", [sc "a" "x", sc "b" "X"]⟩,
      ⟨"b_list_satisfies_not", [sc "a" "x", ls "b" ["x"]]⟩
    ] },
  { name := "values_with_comma_and_space_subset_conflict"
    keyShapes := []
    conjunct := [.contains "tags" "a, b", .subsetOf "tags" ["a", "b"]]
    envs := [
      ⟨"list_comma_item", [ls "tags" ["a, b"]]⟩,
      ⟨"list_split_items", [ls "tags" ["a", "b"]]⟩,
      ⟨"empty_list", [ls "tags" []]⟩,
      ⟨"missing", []⟩
    ] },
  { name := "values_with_comma_and_space_subset_sat"
    keyShapes := []
    conjunct := [.contains "tags" "a, b", .subsetOf "tags" ["A, B", "c"]]
    envs := [
      ⟨"list_comma_item", [ls "tags" ["a, b"]]⟩,
      ⟨"list_split_items", [ls "tags" ["a", "b"]]⟩,
      ⟨"missing", []⟩
    ] }
]

def renderAll : String :=
  "{\n  \"vectors\": " ++ jsonArray "  " (vectors.map jsonVector) ++ "\n}"

end GenVectors

def main : IO Unit := do
  let mut seen : List String := []
  for v in GenVectors.vectors do
    if seen.contains v.name then
      throw (IO.userError s!"duplicate vector name: {v.name}")
    seen := v.name :: seen
    match GenVectors.validateVector v with
    | .ok () => pure ()
    | .error msg => throw (IO.userError msg)
  IO.println GenVectors.renderAll

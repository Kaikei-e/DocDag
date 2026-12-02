import DocDagFormal.Semantics

namespace DocDagFormal

/-- Single-literal UNSAT checks mirroring the second pass of
    `internal/lint/domain.go` (`contradictoryAttrs`). -/
def atomConflict (shapes : KeyShapes) : Atom → Bool
  | .eq k v | .contains k v =>
    match (shapes k).domain with
    | some dom => !containsFold dom v
    | none => false
  | .subsetOf k vs =>
    (shapes k).neverEmpty &&
      (vs.isEmpty ||
        match (shapes k).domain with
        | some dom => disjointFold vs dom
        | none => false)
  | _ => false

/-- Pairwise UNSAT checks mirroring `contradictoryLiterals` and the pair pass of
    `contradictoryAttrs` in `internal/lint/domain.go`. -/
def pairConflict (shapes : KeyShapes) : Atom → Atom → Bool
  | .eq k1 v1, .eq k2 v2 => k1 == k2 && !foldEq v1 v2
  | .eq k1 v1, .contains k2 v2 => k1 == k2 && !foldEq v1 v2
  | .eq k1 v1, .neq k2 v2 => k1 == k2 && foldEq v1 v2
  | .eq k1 v1, .notContains k2 v2 => k1 == k2 && foldEq v1 v2
  | .eq k1 v1, .subsetOf k2 vs => k1 == k2 && !containsFold vs v1
  | .eq k1 v1, .notSubsetOf k2 vs => k1 == k2 && containsFold vs v1
  | .contains k1 v1, .notContains k2 v2 => k1 == k2 && foldEq v1 v2
  | .contains k1 v1, .subsetOf k2 vs => k1 == k2 && !containsFold vs v1
  | .contains k1 v1, .contains k2 v2 => k1 == k2 && (shapes k1).scalar && !foldEq v1 v2
  | .contains k1 v1, .neq k2 v2 => k1 == k2 && (shapes k1).scalar && foldEq v1 v2
  | .contains k1 v1, .notSubsetOf k2 vs => k1 == k2 && (shapes k1).scalar && containsFold vs v1
  | .subsetOf k1 left, .notSubsetOf k2 right => k1 == k2 && subsetFold left right
  | .subsetOf k1 left, .subsetOf k2 right =>
    k1 == k2 && (shapes k1).neverEmpty &&
      (disjointFold left right ||
        match (shapes k1).domain with
        | some dom => disjointFold (intersectFold left right) dom
        | none => false)
  | _, _ => false

def isUnsat (shapes : KeyShapes) (cs : List Atom) : Bool :=
  cs.any (atomConflict shapes) ||
    cs.any (fun a => cs.any (fun b => pairConflict shapes a b))

end DocDagFormal

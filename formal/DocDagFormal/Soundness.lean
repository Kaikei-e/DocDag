import DocDagFormal.Checker

namespace DocDagFormal

private theorem foldEq_symm {a b : String} (h : foldEq a b = true) : foldEq b a = true := by
  simp [foldEq] at h ⊢
  exact h.symm

private theorem foldEq_trans {a b c : String}
    (hab : foldEq a b = true) (hbc : foldEq b c = true) : foldEq a c = true := by
  simp [foldEq] at hab hbc ⊢
  exact hab.trans hbc

private theorem containsFold_of_foldEq {vs : List String} {x y : String}
    (hx : containsFold vs x = true) (hxy : foldEq x y = true) : containsFold vs y = true := by
  simp [containsFold] at hx ⊢
  rcases hx with ⟨v, hv, hvx⟩
  exact ⟨v, hv, foldEq_trans hvx hxy⟩

private theorem subsetFold_containsFold {sub super : List String} {x : String}
    (hsub : subsetFold sub super = true) (hx : containsFold sub x = true) :
    containsFold super x = true := by
  simp [subsetFold] at hsub
  simp [containsFold] at hx
  rcases hx with ⟨v, hv, hvx⟩
  exact containsFold_of_foldEq (hsub v hv) hvx

private theorem disjointFold_false {a b : List String} {x : String}
    (hdisj : disjointFold a b = true)
    (ha : containsFold a x = true) (hb : containsFold b x = true) : False := by
  simp [disjointFold] at hdisj
  simp [containsFold] at ha
  rcases ha with ⟨u, hu, hux⟩
  have hub := containsFold_of_foldEq hb (foldEq_symm hux)
  have hnot := hdisj u hu
  simp [hub] at hnot

private theorem disjointFold_intersect_false {left right dom : List String} {x : String}
    (hdisj : disjointFold (intersectFold left right) dom = true)
    (hl : containsFold left x = true)
    (hr : containsFold right x = true)
    (hd : containsFold dom x = true) : False := by
  simp [containsFold] at hl
  rcases hl with ⟨u, hu, hux⟩
  have hur := containsFold_of_foldEq hr (foldEq_symm hux)
  have huMem : u ∈ intersectFold left right := by
    simp [intersectFold, hu, hur]
  have hInter : containsFold (intersectFold left right) x = true := by
    simp [containsFold]
    exact ⟨u, huMem, hux⟩
  exact disjointFold_false hdisj hInter hd

private theorem eq_forces_scalar {env : Env} {k v : String}
    (h : evalAtom env (.eq k v) = true) :
    ∃ s, env k = some (.scalar s) ∧ foldEq s v = true := by
  cases hk : env k with
  | none => simp [evalAtom, hk] at h
  | some val =>
    cases val with
    | scalar s =>
      simp [evalAtom, hk] at h
      exact ⟨s, rfl, h⟩
    | list _ => simp [evalAtom, hk] at h

private theorem contains_scalar_forces_scalar {shapes : KeyShapes} {env : Env} {k v : String}
    (hresp : Respects shapes env) (hscalar : (shapes k).scalar = true)
    (h : evalAtom env (.contains k v) = true) :
    ∃ s, env k = some (.scalar s) ∧ foldEq s v = true := by
  have hr := hresp k
  cases hk : env k with
  | none => simp [evalAtom, hk] at h
  | some val =>
    cases val with
    | scalar s =>
      simp [evalAtom, hk] at h
      exact ⟨s, rfl, h⟩
    | list xs =>
      simp [respectsVal, hk] at hr
      have hfalse := hr.1
      simp [hscalar] at hfalse

private theorem subsetOf_neverEmpty_witness {shapes : KeyShapes} {env : Env} {k : String}
    {vs : List String}
    (hresp : Respects shapes env) (hne : (shapes k).neverEmpty = true)
    (h : evalAtom env (.subsetOf k vs) = true) :
    ∃ x,
      containsFold vs x = true ∧
      (∀ us, evalAtom env (.subsetOf k us) = true → containsFold us x = true) ∧
      (match (shapes k).domain with
       | none => True
       | some dom => containsFold dom x = true) := by
  have hr := hresp k
  cases hk : env k with
  | none => simp [evalAtom, hk] at h
  | some val =>
    cases val with
    | scalar s =>
      simp [evalAtom, hk] at h
      simp [respectsVal, hk] at hr
      refine ⟨s, h, ?_, hr⟩
      intro us hus
      simp [evalAtom, hk] at hus
      exact hus
    | list xs =>
      simp [respectsVal, hk] at hr
      rcases hr with ⟨_, hnonempty, hdom⟩
      cases xs with
      | nil => exact False.elim (hnonempty hne rfl)
      | cons x rest =>
        simp [evalAtom, hk] at h
        refine ⟨x, h.1, ?_, ?_⟩
        · intro us hus
          simp [evalAtom, hk] at hus
          exact hus.1
        · cases hd : (shapes k).domain with
          | none => trivial
          | some dom =>
            rw [hd] at hdom
            exact hdom x (by simp)

theorem atomConflict_sound {shapes : KeyShapes} {env : Env} {a : Atom}
    (hresp : Respects shapes env)
    (hc : atomConflict shapes a = true)
    (ha : evalAtom env a = true) : False := by
  cases a with
  | eq k v =>
    rcases eq_forces_scalar ha with ⟨s, hk, hsv⟩
    have hr := hresp k
    simp [respectsVal, hk] at hr
    cases hd : (shapes k).domain with
    | none => simp [atomConflict, hd] at hc
    | some dom =>
      simp [atomConflict, hd] at hc
      rw [hd] at hr
      have hv := containsFold_of_foldEq hr hsv
      simp [hv] at hc
  | contains k v =>
    have hr := hresp k
    cases hd : (shapes k).domain with
    | none => simp [atomConflict, hd] at hc
    | some dom =>
      simp [atomConflict, hd] at hc
      cases hk : env k with
      | none => simp [evalAtom, hk] at ha
      | some val =>
        cases val with
        | scalar s =>
          simp [evalAtom, hk] at ha
          simp [respectsVal, hk, hd] at hr
          have hv := containsFold_of_foldEq hr ha
          simp [hv] at hc
        | list xs =>
          simp [evalAtom, hk, containsFold] at ha
          simp [respectsVal, hk, hd] at hr
          rcases ha with ⟨x, hxMem, hxv⟩
          have hv := containsFold_of_foldEq (hr.2.2 x hxMem) hxv
          simp [hv] at hc
  | subsetOf k vs =>
    simp [atomConflict] at hc
    rcases hc with ⟨hne, hrest⟩
    rcases subsetOf_neverEmpty_witness hresp hne ha with ⟨x, hvs, _, hdom⟩
    rcases hrest with hempty | hdisj
    · cases vs with
      | nil => simp [containsFold] at hvs
      | cons _ _ => simp at hempty
    · cases hd : (shapes k).domain with
      | none => simp [hd] at hdisj
      | some dom =>
        simp [hd] at hdisj hdom
        exact disjointFold_false hdisj hvs hdom
  | neq _ _ | notContains _ _ | notSubsetOf _ _ =>
    simp [atomConflict] at hc

theorem pairConflict_sound {shapes : KeyShapes} {env : Env} {a b : Atom}
    (hresp : Respects shapes env)
    (hc : pairConflict shapes a b = true)
    (ha : evalAtom env a = true)
    (hb : evalAtom env b = true) : False := by
  cases a with
  | eq k1 v1 =>
    rcases eq_forces_scalar ha with ⟨s, hk, hsv⟩
    cases b with
    | eq k2 v2 =>
      simp [pairConflict] at hc
      rcases hc with ⟨rfl, hne⟩
      simp [evalAtom, hk] at hb
      have h12 := foldEq_trans (foldEq_symm hsv) hb
      simp [h12] at hne
    | contains k2 v2 =>
      simp [pairConflict] at hc
      rcases hc with ⟨rfl, hne⟩
      simp [evalAtom, hk] at hb
      have h12 := foldEq_trans (foldEq_symm hsv) hb
      simp [h12] at hne
    | neq k2 v2 =>
      simp [pairConflict] at hc
      rcases hc with ⟨rfl, heq⟩
      simp [evalAtom, hk] at hb
      have hs2 := foldEq_trans hsv heq
      simp [hs2] at hb
    | notContains k2 v2 =>
      simp [pairConflict] at hc
      rcases hc with ⟨rfl, heq⟩
      simp [evalAtom, hk] at hb
      have hs2 := foldEq_trans hsv heq
      simp [hs2] at hb
    | subsetOf k2 vs =>
      simp [pairConflict] at hc
      rcases hc with ⟨rfl, hnot⟩
      simp [evalAtom, hk] at hb
      have hv1 := containsFold_of_foldEq hb hsv
      simp [hv1] at hnot
    | notSubsetOf k2 vs =>
      simp [pairConflict] at hc
      rcases hc with ⟨rfl, hmem⟩
      simp [evalAtom, hk] at hb
      have hs := containsFold_of_foldEq hmem (foldEq_symm hsv)
      simp [hs] at hb
  | contains k1 v1 =>
    cases b with
    | notContains k2 v2 =>
      simp [pairConflict] at hc
      rcases hc with ⟨rfl, heq⟩
      cases hk : env k1 with
      | none => simp [evalAtom, hk] at ha
      | some val =>
        cases val with
        | scalar s =>
          simp [evalAtom, hk] at ha hb
          have hs2 := foldEq_trans ha heq
          simp [hs2] at hb
        | list xs =>
          simp [evalAtom, hk] at ha hb
          have hv2 := containsFold_of_foldEq ha heq
          simp [hv2] at hb
    | subsetOf k2 vs =>
      simp [pairConflict] at hc
      rcases hc with ⟨rfl, hnot⟩
      cases hk : env k1 with
      | none => simp [evalAtom, hk] at ha
      | some val =>
        cases val with
        | scalar s =>
          simp [evalAtom, hk] at ha hb
          have hv1 := containsFold_of_foldEq hb ha
          simp [hv1] at hnot
        | list xs =>
          simp [evalAtom, hk, containsFold] at ha
          simp [evalAtom, hk] at hb
          rcases ha with ⟨x, hxMem, hxv⟩
          have hv1 := containsFold_of_foldEq (hb x hxMem) hxv
          simp [hv1] at hnot
    | contains k2 v2 =>
      simp [pairConflict] at hc
      rcases hc with ⟨⟨rfl, hscalar⟩, hne⟩
      rcases contains_scalar_forces_scalar hresp hscalar ha with ⟨s, hk, hsv⟩
      simp [evalAtom, hk] at hb
      have h12 := foldEq_trans (foldEq_symm hsv) hb
      simp [h12] at hne
    | neq k2 v2 =>
      simp [pairConflict] at hc
      rcases hc with ⟨⟨rfl, hscalar⟩, heq⟩
      rcases contains_scalar_forces_scalar hresp hscalar ha with ⟨s, hk, hsv⟩
      simp [evalAtom, hk] at hb
      have hs2 := foldEq_trans hsv heq
      simp [hs2] at hb
    | notSubsetOf k2 vs =>
      simp [pairConflict] at hc
      rcases hc with ⟨⟨rfl, hscalar⟩, hmem⟩
      rcases contains_scalar_forces_scalar hresp hscalar ha with ⟨s, hk, hsv⟩
      simp [evalAtom, hk] at hb
      have hs := containsFold_of_foldEq hmem (foldEq_symm hsv)
      simp [hs] at hb
    | eq _ _ => simp [pairConflict] at hc
  | subsetOf k1 left =>
    cases b with
    | notSubsetOf k2 right =>
      simp [pairConflict] at hc
      rcases hc with ⟨rfl, hsub⟩
      cases hk : env k1 with
      | none => simp [evalAtom, hk] at ha
      | some val =>
        cases val with
        | scalar s =>
          simp [evalAtom, hk] at ha hb
          have hsr := subsetFold_containsFold hsub ha
          simp [hsr] at hb
        | list xs =>
          simp [evalAtom, hk] at ha hb
          rcases hb with ⟨x, hxMem, hxNot⟩
          have hxr := subsetFold_containsFold hsub (ha x hxMem)
          simp [hxr] at hxNot
    | subsetOf k2 right =>
      simp [pairConflict] at hc
      rcases hc with ⟨⟨rfl, hne⟩, hrest⟩
      rcases subsetOf_neverEmpty_witness hresp hne ha with ⟨x, hleft, hother, hdom⟩
      have hright := hother right hb
      rcases hrest with hdisj | hdomDisj
      · exact disjointFold_false hdisj hleft hright
      · cases hd : (shapes k1).domain with
        | none => simp [hd] at hdomDisj
        | some dom =>
          simp [hd] at hdomDisj hdom
          exact disjointFold_intersect_false hdomDisj hleft hright hdom
    | _ => simp [pairConflict] at hc
  | neq _ _ | notContains _ _ | notSubsetOf _ _ =>
    cases b <;> simp [pairConflict] at hc

/-- Soundness: if `isUnsat shapes cs = true`, no shape-respecting environment satisfies `cs`. -/
theorem isUnsat_sound {shapes : KeyShapes} {cs : List Atom}
    (h : isUnsat shapes cs = true) :
    ∀ env : Env, Respects shapes env → evalConj env cs = false := by
  intro env hresp
  cases hsat : evalConj env cs
  · rfl
  · simp [evalConj] at hsat
    simp [isUnsat] at h
    rcases h with ⟨a, haMem, hconf⟩ | ⟨a, haMem, b, hbMem, hconf⟩
    · exact False.elim (atomConflict_sound hresp hconf (hsat a haMem))
    · exact False.elim (pairConflict_sound hresp hconf (hsat a haMem) (hsat b hbMem))

/-- Disjoint `subset_of` clauses on a possibly-empty list key remain satisfiable by `[]`,
    even when the key declares a closed domain. -/
theorem subsetOf_disjoint_sat (shapes : KeyShapes) (k : String) (a b : List String)
    (hNotScalar : (shapes k).scalar = false)
    (hMayBeEmpty : (shapes k).neverEmpty = false) :
    ∃ env : Env, Respects shapes env ∧ evalConj env [.subsetOf k a, .subsetOf k b] = true := by
  refine ⟨fun j => if j = k then some (.list []) else none, ?_, ?_⟩
  · intro j
    by_cases hjk : j = k
    · subst hjk
      simp [respectsVal, hNotScalar, hMayBeEmpty]
      cases (shapes j).domain <;> simp
    · simp [respectsVal, hjk]
  · simp [evalConj, evalAtom]

end DocDagFormal

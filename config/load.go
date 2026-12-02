package config

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/Kaikei-e/DocDag/model"
)

// Options are the inputs a CLI invocation contributes to configuration
// resolution. Flags win over the config file, which wins over the preset.
type Options struct {
	Root       string
	Dir        string
	ConfigPath string
}

// DiscoveryPaths lists the well-known documents directories, in priority order.
func DiscoveryPaths() []string {
	return []string{
		"docs/adr",
		"doc/adr",
		"docs/decisions",
		"docs/ADR",
		"adr",
	}
}

// Discover returns the first well-known documents directory below root that
// exists and holds at least one document matching the preset filename pattern.
func Discover(root string, norm IDNormalizer) (string, error) {
	for _, candidate := range DiscoveryPaths() {
		dir := filepath.Join(root, filepath.FromSlash(candidate))
		info, err := os.Stat(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		// A candidate that exists but cannot be read is not the same as an
		// absent one: falling through would validate a directory nobody named.
		if err != nil {
			return "", fmt.Errorf("read documents directory %s: %w", dir, err)
		}
		if !info.IsDir() {
			return "", fmt.Errorf("documents candidate %s is not a directory", dir)
		}
		exact, err := matchesOnDiskCase(root, candidate)
		if err != nil {
			return "", fmt.Errorf("read documents directory %s: %w", dir, err)
		}
		if !exact {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return "", fmt.Errorf("read documents directory %s: %w", dir, err)
		}
		for _, entry := range entries {
			if entry.IsDir() || !norm.MatchesFilename(entry.Name()) {
				continue
			}
			return dir, nil
		}
	}
	return "", fmt.Errorf("no well-known documents directory under %s: %w", root, model.ErrNoDocuments)
}

// matchesOnDiskCase reports whether every component of the slash-separated
// candidate exists under root spelled exactly this way. A plain stat cannot
// tell: on a case-insensitive filesystem it also answers for docs/ADR when
// asked about docs/adr.
func matchesOnDiskCase(root, candidate string) (bool, error) {
	parent := root
	for component := range strings.SplitSeq(candidate, "/") {
		if component == "" || component == "." {
			continue
		}
		if component == ".." {
			parent = filepath.Join(parent, "..")
			continue
		}
		entries, err := os.ReadDir(parent)
		if err != nil {
			return false, err
		}
		if !slices.ContainsFunc(entries, func(e fs.DirEntry) bool { return e.Name() == component }) {
			return false, nil
		}
		parent = filepath.Join(parent, component)
	}
	return true, nil
}

// LoadBytes decodes a docdag.yaml payload into a partial configuration.
// name identifies the source in decode error messages.
func LoadBytes(src []byte, name string) (Config, error) {
	var cfg Config
	if err := yaml.UnmarshalWithOptions(src, &cfg, yaml.DisallowUnknownField()); err != nil {
		if name == "" {
			name = DefaultConfigFile
		}
		return Config{}, fmt.Errorf("decode configuration %s: %v: %w", name, err, model.ErrInvalidConfig)
	}
	return cfg, nil
}

// Load reads a docdag.yaml file into a partial configuration.
func Load(path string) (Config, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read configuration %s: %w", path, err)
	}
	return LoadBytes(src, path)
}

// Merge overlays a partial configuration onto a base, returning the effective
// configuration. Top-level keys replace their base counterpart wholesale, then
// extend: merges named entries onto the result and clears Extend.
func Merge(base, override Config) Config {
	merged := base
	if merged.extendErr == nil {
		if override.extendErr != nil {
			merged.extendErr = override.extendErr
		} else if err := validateExtend(base, override); err != nil {
			merged.extendErr = err
		}
	}
	if override.Preset != "" {
		merged.Preset = override.Preset
	}
	if override.PresetVersion != 0 {
		merged.PresetVersion = override.PresetVersion
	}
	if override.Dir != "" {
		merged.Dir = override.Dir
	}
	if override.ID != "" {
		merged.ID = override.ID
	}
	if override.IDWidth != 0 {
		merged.IDWidth = override.IDWidth
	}
	if override.StatusField != "" {
		merged.StatusField = override.StatusField
	}
	if override.Template != "" {
		merged.Template = override.Template
	}
	if override.Filename != "" {
		merged.Filename = override.Filename
	}
	if override.SupersedeNote != "" {
		merged.SupersedeNote = override.SupersedeNote
	}
	if len(override.StatusValues) > 0 {
		merged.StatusValues = slices.Clone(override.StatusValues)
	}
	// The kinds are a vocabulary, not a set of defaults to extend: a corpus
	// that writes kinds: describes every kind it has, the way writing edges:
	// describes every edge it has.
	if override.Kinds != nil {
		merged.Kinds = maps.Clone(override.Kinds)
	}
	// The field declarations are a vocabulary too: a corpus that writes fields:
	// describes every field it declares, and an explicitly empty map says it
	// declares none.
	if override.Fields != nil {
		merged.Fields = maps.Clone(override.Fields)
	}
	// A period is one declaration rather than a set, so writing one replaces
	// the preset's: a corpus that dates its documents differently says so once.
	if override.Period != nil {
		merged.Period = override.Period
	}
	if override.Edges != nil {
		merged.Edges = slices.Clone(override.Edges)
	}
	if override.DerivedEdges != nil {
		merged.DerivedEdges = slices.Clone(override.DerivedEdges)
	}
	if override.Rules != nil {
		merged.Rules = slices.Clone(override.Rules)
	}
	if override.Projections != nil {
		merged.Projections = slices.Clone(override.Projections)
	}
	if override.PathConstraints != nil {
		merged.PathConstraints = slices.Clone(override.PathConstraints)
	}
	if override.Binding != "" {
		merged.Binding = override.Binding
	}
	merged.References = mergeReferences(base.References, override.References)
	if override.AcyclicUnion {
		merged.AcyclicUnion = true
	}
	if len(override.Structural) > 0 {
		merged.Structural = maps.Clone(override.Structural)
	}
	if override.Sections != nil {
		merged.Sections = override.Sections
	}
	if override.Edges != nil && override.Projections == nil {
		var replaced map[string]bool
		if override.Extend != nil && len(override.Extend.Projections) > 0 {
			replaced = make(map[string]bool, len(override.Extend.Projections))
			for _, spec := range override.Extend.Projections {
				if spec.Name != "" {
					replaced[spec.Name] = true
				}
			}
		}
		merged = dropUnsupportedProjections(merged, replaced)
	}
	// Retarget inherited rules, projections and derived edges before applying
	// extend: so user-written extend entries keep the exact attribute names they
	// declared against the new status_field.
	if merged.StatusField != base.StatusField {
		if override.Rules == nil {
			merged.Rules = retargetRules(merged.Rules, base.StatusField, merged.StatusField)
		}
		if override.Projections == nil {
			merged.Projections = retargetProjections(merged.Projections, base.StatusField, merged.StatusField)
		}
		if override.DerivedEdges == nil {
			merged.DerivedEdges = retargetDerivedEdges(merged.DerivedEdges, base.StatusField, merged.StatusField)
		}
	}
	if override.Extend != nil && merged.extendErr == nil {
		ext := override.Extend
		merged.Kinds = mergeMap(merged.Kinds, ext.Kinds)
		merged.Fields = mergeMap(merged.Fields, ext.Fields)
		merged.Edges = mergeNamed(merged.Edges, ext.Edges, func(s EdgeSpec) string { return s.Name })
		merged.Rules = mergeNamed(merged.Rules, ext.Rules, func(r Rule) string { return r.Name })
		merged.Projections = mergeNamed(merged.Projections, ext.Projections, func(p ProjectionSpec) string { return p.Name })
		merged.PathConstraints = mergeNamed(merged.PathConstraints, ext.PathConstraints, func(p PathConstraint) string { return p.Name })
		merged.Structural = mergeMap(merged.Structural, ext.Structural)
	}
	merged.Extend = nil
	return merged
}

func validateExtend(base, override Config) error {
	ext := override.Extend
	if ext == nil {
		return nil
	}
	conflicts := []struct {
		key  string
		both bool
	}{
		{"kinds", override.Kinds != nil && ext.Kinds != nil},
		{"fields", override.Fields != nil && ext.Fields != nil},
		{"edges", override.Edges != nil && ext.Edges != nil},
		{"rules", override.Rules != nil && ext.Rules != nil},
		{"projections", override.Projections != nil && ext.Projections != nil},
		{"path_constraints", override.PathConstraints != nil && ext.PathConstraints != nil},
		{"structural", override.Structural != nil && ext.Structural != nil},
	}
	for _, c := range conflicts {
		if c.both {
			return fmt.Errorf("cannot specify both top-level %s and extend.%s: %w",
				c.key, c.key, model.ErrInvalidConfig)
		}
	}
	if err := checkNoDuplicateNames("extend.edges", ext.Edges, func(s EdgeSpec) string { return s.Name }); err != nil {
		return err
	}
	if err := checkNoDuplicateNames("extend.rules", ext.Rules, func(r Rule) string { return r.Name }); err != nil {
		return err
	}
	if err := checkNoDuplicateNames("extend.projections", ext.Projections, func(p ProjectionSpec) string { return p.Name }); err != nil {
		return err
	}
	if err := checkNoDuplicateNames("extend.path_constraints", ext.PathConstraints, func(p PathConstraint) string { return p.Name }); err != nil {
		return err
	}
	if ext.Edges != nil {
		if err := checkNoDuplicateNames("extend.edges: base edges", base.Edges, func(s EdgeSpec) string { return s.Name }); err != nil {
			return err
		}
	}
	if ext.Rules != nil {
		if err := checkNoDuplicateNames("extend.rules: base rules", base.Rules, func(r Rule) string { return r.Name }); err != nil {
			return err
		}
	}
	if ext.Projections != nil {
		if err := checkNoDuplicateNames("extend.projections: base projections", base.Projections, func(p ProjectionSpec) string { return p.Name }); err != nil {
			return err
		}
	}
	if ext.PathConstraints != nil {
		if err := checkNoDuplicateNames("extend.path_constraints: base path_constraints", base.PathConstraints, func(p PathConstraint) string { return p.Name }); err != nil {
			return err
		}
	}
	return nil
}

func checkNoDuplicateNames[T any](where string, items []T, nameOf func(T) string) error {
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		name := nameOf(item)
		if name == "" {
			continue
		}
		if seen[name] {
			return fmt.Errorf("%s: duplicate name %q: %w", where, name, model.ErrInvalidConfig)
		}
		seen[name] = true
	}
	return nil
}

func mergeNamed[T any](base, ext []T, nameOf func(T) string) []T {
	if len(ext) == 0 {
		return base
	}
	out := slices.Clone(base)
	index := make(map[string]int, len(out))
	for i, item := range out {
		if name := nameOf(item); name != "" {
			index[name] = i
		}
	}
	for _, item := range ext {
		name := nameOf(item)
		if idx, ok := index[name]; name != "" && ok {
			out[idx] = item
		} else {
			if name != "" {
				index[name] = len(out)
			}
			out = append(out, item)
		}
	}
	return out
}

func mergeMap[K comparable, V any](base, ext map[K]V) map[K]V {
	if len(ext) == 0 {
		return base
	}
	out := make(map[K]V, len(base)+len(ext))
	maps.Copy(out, base)
	maps.Copy(out, ext)
	return out
}

func mergeReferences(base, override ReferencesSpec) ReferencesSpec {
	merged := base
	if override.Dangling != "" {
		merged.Dangling = override.Dangling
	}
	if override.Pattern != "" {
		merged.Pattern = override.Pattern
	}
	if len(override.Scan) > 0 {
		merged.Scan = slices.Clone(override.Scan)
	}
	return merged
}

// retargetRules moves the inherited rules onto a renamed status field. A rule
// that keeps inspecting the old attribute would silently pass, because a
// missing attribute satisfies every "not" clause.
func retargetRules(rules []Rule, from, to string) []Rule {
	out := make([]Rule, 0, len(rules))
	for _, rule := range rules {
		rule.When = retargetCondition(rule.When, from, to)
		out = append(out, rule)
	}
	return out
}

func retargetCondition(c Condition, from, to string) Condition {
	c.Attr = retargetAttrs(c.Attr, from, to)
	if c.Via != nil {
		via := *c.Via
		via.Attr = retargetAttrs(via.Attr, from, to)
		c.Via = &via
	}
	if c.ViaInbound != nil {
		via := *c.ViaInbound
		via.Attr = retargetAttrs(via.Attr, from, to)
		c.ViaInbound = &via
	}
	if len(c.AnyOf) > 0 {
		alts := make([]Condition, len(c.AnyOf))
		for i, alt := range c.AnyOf {
			alts[i] = retargetCondition(alt, from, to)
		}
		c.AnyOf = alts
	}
	if c.Not != nil {
		neg := retargetCondition(*c.Not, from, to)
		c.Not = &neg
	}
	return c
}

// retargetProjections moves the inherited projections onto a renamed status
// field, for the same reason the rules move: a binding projection still reading
// the preset's status key would hold everywhere, and every listing would call
// every document current.
func retargetProjections(projections []ProjectionSpec, from, to string) []ProjectionSpec {
	out := make([]ProjectionSpec, 0, len(projections))
	for _, spec := range projections {
		spec.When = retargetCondition(spec.When, from, to)
		if spec.AnyOf != nil {
			alternatives := make([]ProjectionAlt, 0, len(spec.AnyOf))
			for _, alt := range spec.AnyOf {
				alt.When = retargetCondition(alt.When, from, to)
				alternatives = append(alternatives, alt)
			}
			spec.AnyOf = alternatives
		}
		out = append(out, spec)
	}
	return out
}

// dropUnsupportedProjections drops the inherited projections that read an edge
// type the corpus replaced away, and the binding that named one of them. The
// preset's projections are written against the preset's edges: a corpus that
// declares an edge vocabulary of its own and no projections is not asking for a
// projection it has no vocabulary for, and keeping one would fail validation on
// a configuration nobody wrote. What is binding then falls back on the built-in
// definition, the same answer the corpus got before it had projections at all.
func dropUnsupportedProjections(cfg Config, keep map[string]bool) Config {
	kept := make([]ProjectionSpec, 0, len(cfg.Projections))
	for _, spec := range cfg.Projections {
		if !keep[spec.Name] && !cfg.supports(spec) {
			if cfg.Binding == spec.Name {
				cfg.Binding = ""
			}
			continue
		}
		kept = append(kept, spec)
	}
	cfg.Projections = kept
	return cfg
}

// supports reports whether every edge type a projection reads is declared.
func (c Config) supports(spec ProjectionSpec) bool {
	for _, cond := range spec.Conditions() {
		for _, clause := range cond.EdgeClauses() {
			if _, ok := c.Edge(model.EdgeType(clause.Edge)); !ok {
				return false
			}
		}
		for _, clause := range cond.ViaClauses() {
			if _, ok := c.Edge(model.EdgeType(clause.Edge)); !ok {
				return false
			}
		}
	}
	return true
}

// retargetAttrs moves one attribute clause onto a renamed key, copying the map
// so the inherited configuration keeps the clause it was written with.
func retargetAttrs(attrs map[string]AttrCondition, from, to string) map[string]AttrCondition {
	cond, ok := attrs[from]
	if !ok {
		return attrs
	}
	moved := make(map[string]AttrCondition, len(attrs))
	maps.Copy(moved, attrs)
	delete(moved, from)
	moved[to] = cond
	return moved
}

// retargetDerivedEdges moves the inherited derived edges onto a renamed status
// field, so a MADR status string keeps deriving its edge.
func retargetDerivedEdges(specs []DerivedEdgeSpec, from, to string) []DerivedEdgeSpec {
	out := make([]DerivedEdgeSpec, 0, len(specs))
	for _, spec := range specs {
		if spec.Field == from {
			spec.Field = to
		}
		out = append(out, spec)
	}
	return out
}

func checkExplicitDir(base, dir string) (string, error) {
	if dir == "" {
		return "", nil
	}
	clean := filepath.Clean(dir)
	absDir := clean
	if !filepath.IsAbs(absDir) {
		absDir = filepath.Join(base, clean)
	}
	info, err := os.Stat(absDir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("documents directory %s does not exist: %w", absDir, model.ErrInvalidConfig)
		}
		return "", fmt.Errorf("read documents directory %s: %w", absDir, model.ErrInvalidConfig)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("documents directory %s is not a directory: %w", absDir, model.ErrInvalidConfig)
	}
	rel := clean
	if filepath.IsAbs(clean) {
		// Paths outside base only require existence: walking from volume root would false-positive on Windows 8.3 short names (e.g. RUNNER~1).
		r, err := filepath.Rel(base, absDir)
		if err != nil || strings.HasPrefix(r, "..") {
			return absDir, nil
		}
		rel = r
	}
	exact, err := matchesOnDiskCase(base, filepath.ToSlash(rel))
	if err != nil {
		return "", fmt.Errorf("read documents directory %s: %w", absDir, model.ErrInvalidConfig)
	}
	if !exact {
		return "", fmt.Errorf("documents directory %s case does not match on-disk path: %w", dir, model.ErrInvalidConfig)
	}
	return absDir, nil
}

// Resolve produces the effective configuration for one CLI invocation,
// including documents-directory discovery when nothing selected one.
func Resolve(opts Options) (Config, error) {
	root := opts.Root
	if root == "" {
		root = "."
	}
	file, from, err := loadOptional(root, opts.ConfigPath)
	if err != nil {
		return Config{}, err
	}
	cfg, err := resolveConfig(file, opts)
	if err != nil {
		return Config{}, err
	}
	if cfg.Multikind() {
		// A kind's directory is written beside the kinds that declare it, so it
		// is read relative to the file that wrote it down rather than to the
		// process's directory: a corpus is described from where it lives.
		baseDir := kindRoot(root, from)
		cfg.Kinds = rootedKinds(cfg.Kinds, baseDir)
		for _, written := range []map[string]KindSpec{file.Kinds, extendKinds(file.Extend)} {
			for _, name := range slices.Sorted(maps.Keys(written)) {
				if dir := written[name].Dir; dir != "" {
					if _, err := checkExplicitDir(baseDir, dir); err != nil {
						return Config{}, err
					}
				}
			}
		}
		return cfg, nil
	}
	if opts.Dir != "" {
		resolved, err := checkExplicitDir(root, opts.Dir)
		if err != nil {
			return Config{}, err
		}
		cfg.Dir = resolved
	} else if file.Dir != "" {
		resolved, err := checkExplicitDir(kindRoot(root, from), file.Dir)
		if err != nil {
			return Config{}, err
		}
		cfg.Dir = resolved
	} else if cfg.Dir == "" {
		dir, err := Discover(root, cfg.Normalizer())
		if err != nil {
			return Config{}, err
		}
		cfg.Dir = dir
	}
	return cfg, nil
}

// ResolveBytes decodes a docdag.yaml payload and applies preset merging and
// validation like Resolve, without requiring any configured directories to
// exist in the working tree (the caller checks out a revision elsewhere).
func ResolveBytes(src []byte, opts Options) (Config, error) {
	root := opts.Root
	if root == "" {
		root = "."
	}
	file, err := LoadBytes(src, opts.ConfigPath)
	if err != nil {
		return Config{}, err
	}
	cfg, err := resolveConfig(file, opts)
	if err != nil {
		return Config{}, err
	}
	if cfg.Multikind() {
		cfg.Kinds = rootedKinds(cfg.Kinds, root)
		return cfg, nil
	}
	if cfg.Dir != "" {
		dir := filepath.FromSlash(cfg.Dir)
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(root, dir)
		} else {
			dir = filepath.Clean(dir)
		}
		cfg.Dir = dir
	}
	return cfg, nil
}

func resolveConfig(file Config, opts Options) (Config, error) {
	if err := validateWrittenIdentity(file); err != nil {
		return Config{}, err
	}
	base, err := Preset(file.Preset)
	if err != nil {
		return Config{}, err
	}
	cfg := Merge(base, file)
	if cfg.Multikind() && file.IDWidth != 0 {
		return Config{}, fmt.Errorf("id_width %d describes nothing beside kinds, which declare their own id patterns: %w",
			file.IDWidth, model.ErrInvalidConfig)
	}
	if opts.Dir != "" {
		cfg.Dir = opts.Dir
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func extendKinds(ext *ExtendSpec) map[string]KindSpec {
	if ext == nil {
		return nil
	}
	return ext.Kinds
}

// validateWrittenIdentity rejects a configuration file that writes a top-level
// id_width alongside kinds or a top-level id pattern. Only the file can be
// asked this: ADRPreset supplies DefaultIDWidth, so the merged configuration
// cannot distinguish an inherited width from an explicitly written one.
func validateWrittenIdentity(file Config) error {
	if file.ID != "" && file.IDWidth != 0 {
		return fmt.Errorf("id_width %d describes nothing beside id %q, which declares its own identifier pattern: %w",
			file.IDWidth, file.ID, model.ErrInvalidConfig)
	}
	if (file.Multikind() || len(extendKinds(file.Extend)) > 0) && file.IDWidth != 0 {
		return fmt.Errorf("id_width %d describes nothing beside kinds, which declare their own id patterns: %w",
			file.IDWidth, model.ErrInvalidConfig)
	}
	return nil
}

// kindRoot is the directory kind directories are resolved against: the one
// holding the configuration file that declared them, or the root when no file
// did.
func kindRoot(root, from string) string {
	if from == "" {
		return root
	}
	return filepath.Dir(from)
}

// rootedKinds resolves each kind's directory against root, leaving an absolute
// one alone, so every caller can open a kind's directory without knowing where
// the configuration came from.
func rootedKinds(kinds map[string]KindSpec, root string) map[string]KindSpec {
	rooted := make(map[string]KindSpec, len(kinds))
	for name, spec := range kinds {
		dir := filepath.FromSlash(spec.Dir)
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(root, dir)
		}
		spec.Dir = dir
		rooted[name] = spec
	}
	return rooted
}

// loadOptional reads the named configuration file, or the one at the root when
// none was named, and reports the path it read. A root without a configuration
// file is not an error, and reports no path.
func loadOptional(root, path string) (Config, string, error) {
	if path == "" {
		candidate := filepath.Join(root, DefaultConfigFile)
		if _, err := os.Stat(candidate); err != nil {
			return Config{}, "", nil
		}
		path = candidate
	}
	cfg, err := Load(path)
	return cfg, path, err
}

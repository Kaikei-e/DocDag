// Package parse turns Markdown files with YAML frontmatter into documents: the
// frontmatter split, a strict YAML decode, body links and derived edges.
package parse

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/parser"

	"github.com/Kaikei-e/DocDag/config"
	"github.com/Kaikei-e/DocDag/model"
)

// Delimiter opens and closes a frontmatter block.
const Delimiter = "---"

const markdownExt = ".md"

// Document is one Markdown file after parsing and before graph construction.
// FrontmatterLine, BodyLine and KeyLines are 1-based file lines, zero when
// unknown, so a finding can name the exact key or body line it is about.
//
// Kind is the kind whose directory the file was read from, empty on a
// single-kind corpus. Identity is the token the identifier was read from: the
// file name under the default single-kind rules, and under a declared id
// pattern (top-level or per-kind) the frontmatter id where the document writes
// one and the name's stem where it does not. A finding quotes it when the token
// yields no identifier at all, which is the one case where a document exists
// with an empty ID.
type Document struct {
	Path            string
	Name            string
	ID              model.ID
	Kind            string
	Identity        string
	Frontmatter     map[string]any
	Body            string
	HasFrontmatter  bool
	MatchesPattern  bool
	FrontmatterLine int
	BodyLine        int
	KeyLines        map[string]int
	Err             error
}

// FrontmatterError is a frontmatter decode failure with the position of the
// offending token. UnmarshalFrontmatter reports it relative to the first line
// of the block; File offsets it onto the file.
type FrontmatterError struct {
	Message string
	Line    int
	Column  int
}

func (e *FrontmatterError) Error() string {
	return fmt.Sprintf("decode frontmatter at line %d, column %d: %s", e.Line, e.Column, e.Message)
}

// byteOrderMark is what a Windows editor may write in front of the opening
// delimiter. It belongs to neither the frontmatter block nor the body.
var byteOrderMark = []byte{0xEF, 0xBB, 0xBF}

// FrontmatterSpan reports the byte range of the frontmatter block inside src:
// start is the first byte after the opening delimiter line, end the first byte
// of the closing delimiter line. ok is false when src carries no terminated
// block. Both CRLF and LF line endings delimit a block, so a document authored
// on Windows is managed like any other.
func FrontmatterSpan(src []byte) (start, end int, ok bool) {
	offset := 0
	if bytes.HasPrefix(src, byteOrderMark) {
		offset = len(byteOrderMark)
	}
	opening, next := readLine(src[offset:])
	if !isDelimiter(opening) {
		return 0, 0, false
	}
	start = offset + next
	for pos := start; pos < len(src); {
		line, advance := readLine(src[pos:])
		if isDelimiter(line) {
			return start, pos, true
		}
		pos += advance
	}
	return 0, 0, false
}

// SplitFrontmatter separates a leading delimited YAML block from the body. ok
// is false when the file does not open with a frontmatter delimiter.
func SplitFrontmatter(src []byte) (frontmatter, body []byte, ok bool) {
	start, end, ok := FrontmatterSpan(src)
	if !ok {
		return nil, src, false
	}
	_, next := readLine(src[end:])
	return src[start:end], src[end+next:], true
}

// readLine splits the first line off src, returning it without its line ending
// and the offset the next line starts at.
func readLine(src []byte) (line []byte, next int) {
	if end := bytes.IndexByte(src, '\n'); end >= 0 {
		return bytes.TrimSuffix(src[:end], []byte("\r")), end + 1
	}
	return src, len(src)
}

func isDelimiter(line []byte) bool { return string(line) == Delimiter }

// UnmarshalFrontmatter decodes a frontmatter block with a strict YAML parser.
// Unknown keys stay allowed: other repositories carry extra frontmatter fields.
// The parser already rejects duplicate keys, so strictness needs no option.
//
// Every scalar YAML would type as a number comes back as the text it was
// written as instead. Nothing DocDag reads out of frontmatter is a quantity —
// an identifier is a name that happens to be spelled in digits — and YAML reads
// a leading zero as octal, so `supersedes: [0011]` decoded as a number is 9 and
// the edge lands on document 0009 without a word said. Reading the literal
// token is what makes an unquoted reference resolve exactly as the quoted one
// does, and it puts `0x1f` and `0o17`, which used to resolve to some other
// document too, in front of the invalid_ref check where they belong.
func UnmarshalFrontmatter(src []byte) (map[string]any, error) {
	if len(bytes.TrimSpace(src)) == 0 {
		return nil, nil
	}
	var fm map[string]any
	if err := yaml.Unmarshal(src, &fm); err != nil {
		return nil, frontmatterError(err)
	}
	literal, ok := literalScalars(fm, documentBody(src)).(map[string]any)
	if !ok {
		return fm, nil
	}
	return literal, nil
}

// documentBody returns the syntax tree of the frontmatter block, or nil when it
// does not parse a second time. The decoder has already accepted the block by
// the time this is asked, so nil means only that the literal text cannot be
// recovered, and the decoded values stand as they are.
func documentBody(src []byte) ast.Node {
	file, err := parser.ParseBytes(src, 0)
	if err != nil || len(file.Docs) == 0 || file.Docs[0] == nil {
		return nil
	}
	return file.Docs[0].Body
}

// literalScalars walks a decoded value beside the syntax tree it came from,
// replacing every scalar YAML typed as a number with the text it was written
// as. A value whose node is missing, or whose node has a shape the decoded
// value does not, is left exactly as the decoder produced it: an alias and an
// explicit `!!int 0011` keep their decoded form, because there the author asked
// for a number rather than merely wrote digits down.
func literalScalars(value any, node ast.Node) any {
	node = deref(node)
	switch v := value.(type) {
	case map[string]any:
		values := mappingValues(node)
		if values == nil {
			return v
		}
		for key, item := range v {
			v[key] = literalScalars(item, values[key])
		}
		return v
	case []any:
		items := sequenceValues(node)
		if len(items) != len(v) {
			return v
		}
		for i, item := range v {
			v[i] = literalScalars(item, items[i])
		}
		return v
	case string, nil:
		// A string is already the text it was written as, and a null names
		// nothing; neither can be the octal this walk is here for.
		return v
	default:
		if text, ok := numberLiteral(node); ok {
			return text
		}
		return v
	}
}

// deref looks through an anchor to the node it names: `&latest 0011` is the
// scalar 0011 under a name, and the name changes nothing about the text.
func deref(node ast.Node) ast.Node {
	if anchor, ok := node.(*ast.AnchorNode); ok {
		return anchor.Value
	}
	return node
}

// mappingValues indexes a mapping node by the text of its keys, so a decoded
// map can be walked beside it. A node that is not a mapping indexes to nothing,
// which stops the walk rather than guessing at a correspondence.
func mappingValues(node ast.Node) map[string]ast.Node {
	var pairs []*ast.MappingValueNode
	switch body := node.(type) {
	case *ast.MappingNode:
		pairs = body.Values
	case *ast.MappingValueNode:
		pairs = []*ast.MappingValueNode{body}
	default:
		return nil
	}
	values := make(map[string]ast.Node, len(pairs))
	for _, pair := range pairs {
		if pair == nil || pair.Key == nil {
			continue
		}
		if tk := pair.Key.GetToken(); tk != nil {
			values[tk.Value] = pair.Value
		}
	}
	return values
}

// sequenceValues returns the items of a sequence node, and nothing for a node
// that is not one.
func sequenceValues(node ast.Node) []ast.Node {
	seq, isSequence := node.(*ast.SequenceNode)
	if !isSequence {
		return nil
	}
	return seq.Values
}

// numberLiteral reports the text a numeric scalar was written as. Only the node
// types YAML resolves to a number answer: a quoted string is already its own
// text, and a block scalar's token is the `|` indicator rather than its
// content.
func numberLiteral(node ast.Node) (string, bool) {
	switch node.(type) {
	case *ast.IntegerNode, *ast.FloatNode, *ast.InfinityNode, *ast.NanNode:
	default:
		return "", false
	}
	tk := node.GetToken()
	if tk == nil {
		return "", false
	}
	return tk.Value, true
}

// frontmatterError lifts goccy's position and message out of a decode failure,
// leaving the multi-line source excerpt behind: a finding occupies one line and
// carries its position in fields.
func frontmatterError(err error) *FrontmatterError {
	var located yaml.Error
	if !errors.As(err, &located) {
		return &FrontmatterError{Message: err.Error()}
	}
	fe := &FrontmatterError{Message: located.GetMessage()}
	if tk := located.GetToken(); tk != nil && tk.Position != nil {
		fe.Line, fe.Column = tk.Position.Line, tk.Position.Column
	}
	return fe
}

// embeddedPosition matches the position a decode failure writes into its own
// text, such as the earlier definition a duplicate key names.
var embeddedPosition = regexp.MustCompile(`\[(\d+):(\d+)\]`)

// offsetBy moves a block-relative failure onto the file. The message counts
// from the block's first line too, so a reader is not told two positions.
func (e *FrontmatterError) offsetBy(first int) *FrontmatterError {
	message := embeddedPosition.ReplaceAllStringFunc(e.Message, func(match string) string {
		parts := embeddedPosition.FindStringSubmatch(match)
		line, err := strconv.Atoi(parts[1])
		if err != nil {
			return match
		}
		return fmt.Sprintf("[%d:%s]", first+line, parts[2])
	})
	return &FrontmatterError{Message: message, Line: first + e.Line, Column: e.Column}
}

// KeyLines reports the line of every top-level key in a frontmatter block,
// 1-based and relative to the first line of the block. A block that does not
// parse has no keys; the decode failure is reported separately.
func KeyLines(src []byte) map[string]int {
	file, err := parser.ParseBytes(src, 0)
	if err != nil {
		return nil
	}
	lines := make(map[string]int)
	for _, doc := range file.Docs {
		switch body := doc.Body.(type) {
		case *ast.MappingNode:
			for _, value := range body.Values {
				recordKeyLine(lines, value)
			}
		case *ast.MappingValueNode:
			recordKeyLine(lines, body)
		}
	}
	return lines
}

func recordKeyLine(lines map[string]int, value *ast.MappingValueNode) {
	if value == nil || value.Key == nil {
		return
	}
	tk := value.Key.GetToken()
	if tk == nil || tk.Position == nil {
		return
	}
	if _, seen := lines[tk.Value]; !seen {
		lines[tk.Value] = tk.Position.Line
	}
}

// File parses one Markdown file under the single-kind identity rules: the file
// name carries the identity by default, or frontmatter id (falling back to the
// filename stem) when cfg.ID is set. A frontmatter decode failure is recorded
// on the returned document rather than returned, so later checks still run.
func File(path string, cfg config.Config) (*Document, error) {
	return KindFile(path, cfg, "")
}

// KindFile parses one Markdown file as a document of the named kind: the
// frontmatter id key carries the identity where the document writes one, and
// the file name's stem otherwise. A file that yields neither is a document
// without an identity, which CheckDocuments reports rather than skips.
func KindFile(path string, cfg config.Config, kind string) (*Document, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read document %s: %w", path, err)
	}
	return Source(path, src, cfg, kind), nil
}

// Source parses src as the document the corpus would read at path: under the
// named kind's identity rules, or the single-kind ones when kind is empty. It
// is how a document that is not on disk yet is read the way it will be.
func Source(path string, src []byte, cfg config.Config, kind string) *Document {
	doc := readDocument(path, src)
	switch {
	case kind != "":
		doc.Kind = kind
		// A kind names a directory of its own, so membership of that directory
		// is what makes a file one of its documents. There is no file-name
		// pattern to fall short of, and a file that yields no identity is
		// reported rather than passed over in silence.
		doc.MatchesPattern = true
		doc.Identity = declaredIdentity(doc)
		if id, ok := cfg.KindNormalizer(kind).Normalize(doc.Identity); ok {
			doc.ID = id
		}
	case cfg.ID != "":
		doc.Identity = declaredIdentity(doc)
		if id, ok := cfg.Normalizer().Normalize(doc.Identity); ok && id != "" {
			doc.ID = id
			doc.MatchesPattern = true
		}
	default:
		norm := cfg.Normalizer()
		doc.MatchesPattern = norm.MatchesFilename(doc.Name)
		doc.Identity = doc.Name
		if id, ok := norm.Normalize(doc.Name); ok {
			doc.ID = id
		}
	}
	return doc
}

func declaredIdentity(doc *Document) string {
	if written, ok := Attr(doc.Frontmatter, config.KeyID); ok {
		return strings.TrimSpace(written)
	}
	return strings.TrimSuffix(doc.Name, markdownExt)
}

// readDocument reads one Markdown source into a document: the frontmatter split
// from the body, decoded, and located. It settles everything but identity,
// which is the one thing the kinds disagree about.
func readDocument(path string, src []byte) *Document {
	doc := &Document{Path: path, Name: filepath.Base(path)}

	frontmatter, body, ok := SplitFrontmatter(src)
	doc.Body = string(body)
	// The body is a suffix of the file, so what precedes it locates its first
	// line without re-walking the block.
	doc.BodyLine = 1 + bytes.Count(src[:len(src)-len(body)], []byte("\n"))
	if !ok {
		return doc
	}
	doc.HasFrontmatter = true
	// The block always opens the file, so its first line is the line after the
	// delimiter and every position inside it offsets by the delimiter line.
	doc.FrontmatterLine = 1
	fm, err := UnmarshalFrontmatter(frontmatter)
	if err != nil {
		var fe *FrontmatterError
		errors.As(err, &fe)
		doc.Err = fe.offsetBy(doc.FrontmatterLine)
		return doc
	}
	doc.Frontmatter = fm
	doc.KeyLines = make(map[string]int, len(fm))
	for key, line := range KeyLines(frontmatter) {
		doc.KeyLines[key] = doc.FrontmatterLine + line
	}
	return doc
}

// Localize rewrites document paths the way a caller would type them: forward
// slashes, and relative to base when the document lives under it.
func Localize(docs []*Document, base string) {
	for _, doc := range docs {
		doc.Path = LocalPath(base, doc.Path)
	}
}

// LocalPath rewrites one path the way a caller standing in base would type it.
func LocalPath(base, path string) string {
	if !filepath.IsAbs(path) {
		return filepath.ToSlash(path)
	}
	rel, err := filepath.Rel(base, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return filepath.ToSlash(path)
	}
	return filepath.ToSlash(rel)
}

// IsExempt reports whether name in dir is a conventional non-document file
// (dotfile, underscore-prefixed note, README/index/template, or the configured
// template) that directory scans skip.
func IsExempt(name, dir string, cfg config.Config) bool {
	if strings.HasPrefix(name, "_") || strings.HasPrefix(name, ".") {
		return true
	}
	if strings.EqualFold(name, "README.md") || strings.EqualFold(name, "index.md") || strings.EqualFold(name, "template.md") {
		return true
	}
	if cfg.Template != "" && filepath.Base(cfg.Template) == name {
		tplDir := filepath.Dir(cfg.Template)
		if tplDir == "." || tplDir == "" || tplDir == dir || filepath.Clean(tplDir) == filepath.Clean(dir) || strings.HasSuffix(filepath.ToSlash(dir), "/"+filepath.ToSlash(tplDir)) {
			return true
		}
	}
	return false
}

// Dir parses the Markdown files directly in dir whose name (or frontmatter id
// when cfg.ID is set) matches the configured identity pattern. Exempt and
// non-matching files are not returned as documents.
func Dir(dir string, cfg config.Config) ([]*Document, error) {
	entries, err := markdownEntries(dir)
	if err != nil {
		return nil, err
	}
	docs := make([]*Document, 0, len(entries))
	for _, name := range entries {
		if IsExempt(name, dir, cfg) {
			continue
		}
		doc, err := File(filepath.Join(dir, name), cfg)
		if err != nil {
			return nil, err
		}
		if !doc.MatchesPattern || doc.ID == "" {
			continue
		}
		docs = append(docs, doc)
	}
	return docs, nil
}

// Unmanaged returns the paths of Markdown files directly in dir that are
// not managed documents and are not exempt.
func Unmanaged(dir string, cfg config.Config) []string {
	entries, err := markdownEntries(dir)
	if err != nil {
		return nil
	}
	if cfg.ID != "" {
		// With cfg.ID, identity can come from frontmatter id: rather than the
		// filename alone, so management is decided by parsing the file.
		var unmanaged []string
		for _, name := range entries {
			if IsExempt(name, dir, cfg) {
				continue
			}
			doc, err := File(filepath.Join(dir, name), cfg)
			if err != nil || !doc.MatchesPattern || doc.ID == "" {
				unmanaged = append(unmanaged, filepath.Join(dir, name))
			}
		}
		return unmanaged
	}
	norm := cfg.Normalizer()
	var unmanaged []string
	for _, name := range entries {
		if IsExempt(name, dir, cfg) {
			continue
		}
		if !norm.MatchesFilename(name) {
			unmanaged = append(unmanaged, filepath.Join(dir, name))
			continue
		}
		if id, ok := norm.Normalize(name); !ok || id == "" {
			unmanaged = append(unmanaged, filepath.Join(dir, name))
		}
	}
	return unmanaged
}

// KindDir parses every non-exempt Markdown file directly in one kind's
// directory. Unlike Dir it still keeps non-exempt files that yield no
// identity: the directory is what declares a file a document of this kind, so
// a non-exempt file without an identity is a finding rather than another tool's
// file.
func KindDir(dir string, cfg config.Config, kind string) ([]*Document, error) {
	entries, err := markdownEntries(dir)
	if err != nil {
		return nil, err
	}
	docs := make([]*Document, 0, len(entries))
	for _, name := range entries {
		if IsExempt(name, dir, cfg) {
			continue
		}
		doc, err := KindFile(filepath.Join(dir, name), cfg, kind)
		if err != nil {
			return nil, err
		}
		docs = append(docs, doc)
	}
	return docs, nil
}

// Kinds parses every declared kind's directory. The kinds are read in sorted
// name order and each directory in file-name order, so the corpus is assembled
// the same way on every run and an identifier collision names the same first
// document each time.
//
// A directory that is not there is a kind with no documents in it, not a
// failure. A preset declares the whole vocabulary a corpus may grow into —
// `preset: spec` names eight directories — and a vault adopts it before it has
// written its first post-mortem or its first deviation. Refusing to read
// anything until all eight exist would make the one-line adoption the
// documentation promises impossible. Every other error still propagates: an
// unreadable directory is a fact about the machine, not about the corpus.
func Kinds(cfg config.Config) ([]*Document, error) {
	docs := []*Document{}
	for _, name := range cfg.KindNames() {
		dir := cfg.Kinds[name].Dir
		if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		kindDocs, err := KindDir(dir, cfg, name)
		if err != nil {
			return nil, err
		}
		docs = append(docs, kindDocs...)
	}
	return docs, nil
}

// Documents parses the corpus a configuration describes: every kind's
// directory, or the single documents directory of a corpus that declares no
// kinds.
func Documents(cfg config.Config) ([]*Document, error) {
	if cfg.Multikind() {
		return Kinds(cfg)
	}
	return Dir(cfg.Dir, cfg)
}

// markdownEntries lists the Markdown files directly in dir, in the order
// os.ReadDir returns them, which is by file name.
func markdownEntries(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read documents directory %s: %w", dir, err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != markdownExt {
			continue
		}
		names = append(names, entry.Name())
	}
	return names, nil
}

// Attr reads a scalar frontmatter value as a string.
func Attr(fm map[string]any, key string) (string, bool) {
	value, ok := fm[key]
	if !ok {
		return "", false
	}
	return Scalar(value)
}

// Refs reads a list-valued frontmatter key as raw, un-normalized references. A
// scalar value is accepted as a single-element list. invalid holds the entries
// that are not scalars at all, rendered as written: an unquoted wikilink
// decodes as a nested sequence, and dropping it silently would hide the very
// link the tool exists to find.
func Refs(fm map[string]any, key string) (refs, invalid []string) {
	items, ok := listItems(fm, key)
	if !ok {
		return nil, nil
	}
	refs = make([]string, 0, len(items))
	for _, item := range items {
		ref, ok := Scalar(item)
		if !ok {
			invalid = append(invalid, fmt.Sprint(item))
			continue
		}
		if ref = strings.TrimSpace(ref); ref == "" {
			continue
		}
		refs = append(refs, ref)
	}
	return refs, invalid
}

// RefEntry is one entry under an edge key: the raw, un-normalized reference it
// names and the attributes it was written with. Attrs holds the values as YAML
// decoded them, so the caller can report a value that is not a scalar rather
// than lose it; a plain reference carries none.
type RefEntry struct {
	Ref   string
	Attrs map[string]any
}

// RefEntries reads a list-valued frontmatter key as references that may carry
// attributes: a scalar item is a plain reference, and a mapping item naming a
// ref key is an attributed one, the remaining keys being its attributes. As in
// Refs, invalid holds the entries that are neither, rendered as written — a
// mapping without a ref names no document, and a caller must not drop it in
// silence. Only an edge whose spec declares attributes reads its key this way;
// every other edge keeps taking plain references alone.
func RefEntries(fm map[string]any, key string) (entries []RefEntry, invalid []string) {
	items, ok := listItems(fm, key)
	if !ok {
		return nil, nil
	}
	entries = make([]RefEntry, 0, len(items))
	for _, item := range items {
		if ref, isScalar := Scalar(item); isScalar {
			if ref = strings.TrimSpace(ref); ref == "" {
				continue
			}
			entries = append(entries, RefEntry{Ref: ref})
			continue
		}
		entry, ok := attributedEntry(item)
		if !ok {
			invalid = append(invalid, fmt.Sprint(item))
			continue
		}
		entries = append(entries, entry)
	}
	return entries, invalid
}

// attributedEntry reads one mapping item as an attributed reference. A mapping
// whose ref is missing, is not a scalar or is blank names nothing, so it is not
// an entry at all and the caller reports it the way it reports any other item
// that is not a reference.
func attributedEntry(item any) (RefEntry, bool) {
	mapping, isMapping := item.(map[string]any)
	if !isMapping {
		return RefEntry{}, false
	}
	ref, isScalar := Scalar(mapping[config.EdgeRefKey])
	if !isScalar {
		return RefEntry{}, false
	}
	if ref = strings.TrimSpace(ref); ref == "" {
		return RefEntry{}, false
	}
	attrs := make(map[string]any, len(mapping)-1)
	for name, value := range mapping {
		if name != config.EdgeRefKey {
			attrs[name] = value
		}
	}
	return RefEntry{Ref: ref, Attrs: attrs}, true
}

// listItems renders a frontmatter value as the list it stands for: a scalar is
// a one-element list, and a key that is absent or empty is no list at all.
func listItems(fm map[string]any, key string) ([]any, bool) {
	value, ok := fm[key]
	if !ok || value == nil {
		return nil, false
	}
	items, isList := value.([]any)
	if !isList {
		return []any{value}, true
	}
	return items, true
}

// Scalar renders a decoded YAML scalar as the string it was written as, and
// reports whether the value is a scalar at all. UnmarshalFrontmatter already
// hands over every written number as its literal text, so the numeric cases are
// for a frontmatter map assembled in Go rather than read off a document.
func Scalar(value any) (string, bool) {
	switch v := value.(type) {
	case string:
		return v, true
	case bool:
		return strconv.FormatBool(v), true
	case int:
		return strconv.Itoa(v), true
	case int64:
		return strconv.FormatInt(v, 10), true
	case uint64:
		return strconv.FormatUint(v, 10), true
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64), true
	default:
		return "", false
	}
}

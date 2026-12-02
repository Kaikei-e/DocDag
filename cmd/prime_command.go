package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Kaikei-e/DocDag/config"
	"github.com/Kaikei-e/DocDag/internal/render"
)

type shellCmdCategory int

const (
	shellCmdNone shellCmdCategory = iota
	shellCmdSearch
	shellCmdFrontmatter
	shellCmdRead
	shellCmdList
)

type shellToken struct {
	value string
	op    bool
}

func runPrimeHintCommand(cmd *cobra.Command, format string, ifPresent bool, shellCmd string) error {
	cfg, found, err := resolvePrimeConfig(cmd, ifPresent)
	if err != nil {
		return err
	}
	if !found {
		return nil
	}
	root, err := os.Getwd()
	if err != nil {
		return ioErr(fmt.Errorf("working directory: %w", err))
	}
	cfgPath, err := cmd.Flags().GetString(flagConfig)
	if err != nil {
		return usageErr("%v", err)
	}
	var normConfigDir string
	if cfgPath != "" {
		if absCfg, err := filepath.Abs(cfgPath); err == nil {
			normConfigDir = normalizeDir(filepath.Dir(absCfg))
		}
	}
	ph, ok := matchHintCommand(shellCmd, cfg, root, normConfigDir)
	if !ok {
		return nil
	}
	out := cmd.OutOrStdout()
	if format == formatJSON {
		if err := render.PrimeHintJSON(out, ph); err != nil {
			return ioErr(err)
		}
		return nil
	}
	if err := render.PrimeHintText(out, ph); err != nil {
		return ioErr(err)
	}
	return nil
}

func matchHintCommand(command string, cfg config.Config, root, normConfigDir string) (render.PrimeHint, bool) {
	if strings.TrimSpace(command) == "" {
		return render.PrimeHint{}, false
	}
	segments := splitShellSegments(command)
	workDir := root
	loopVars := make(map[string][]string)

	var best render.PrimeHint
	matched := false

	for _, seg := range segments {
		words, readRedirects := stripRedirectionsAndPrefixes(seg)
		if len(words) == 0 {
			continue
		}
		if words[0] == "for" && len(words) >= 4 && words[2] == "in" {
			varName := words[1]
			items := slices.Clone(words[3:])
			loopVars["$"+varName] = items
			loopVars["${"+varName+"}"] = items
			continue
		}
		if words[0] == "cd" {
			workDir = stepWorkDir(workDir, root, words[1:])
			continue
		}

		cmdName := filepath.Base(words[0])
		category := classifyShellInspectCmd(cmdName)
		if category == shellCmdNone {
			continue
		}

		candidates := extractInspectPaths(cmdName, words[1:], readRedirects)
		if len(candidates) == 0 && category == shellCmdList && normalizeDir(workDir) != normalizeDir(root) {
			candidates = []string{workDir}
		}
		if len(candidates) == 0 {
			continue
		}
		expanded := expandLoopVars(candidates, loopVars)
		for _, cand := range expanded {
			ph, ok := matchHintFrom(cand, cfg, root, workDir, normConfigDir)
			if !ok {
				continue
			}
			tailored := buildCommandPrimeHint(cfg, category, cmdName, ph.Kind, ph.Path)
			if !matched || (best.Kind != "file" && tailored.Kind == "file") {
				best = tailored
				matched = true
			}
		}
	}
	return best, matched
}

func classifyShellInspectCmd(name string) shellCmdCategory {
	switch name {
	case "grep", "egrep", "fgrep", "rg", "ag", "ack", "ug", "ugrep":
		return shellCmdSearch
	case "sed", "head", "awk", "gawk", "mawk":
		return shellCmdFrontmatter
	case "cat", "tail", "less", "more", "bat", "batcat", "nl", "tac", "cut":
		return shellCmdRead
	case "ls", "exa", "eza", "find", "fd", "fdfind", "tree", "wc", "stat":
		return shellCmdList
	default:
		return shellCmdNone
	}
}

func buildCommandPrimeHint(cfg config.Config, category shellCmdCategory, cmdName, kind, displayPath string) render.PrimeHint {
	_, hasSupersedes := cfg.Edge(config.EdgeSupersedes)
	hasModality := slices.Contains(cfg.DeclaredFields(), config.FieldModality)
	fields := activeDeclaredFields(cfg)
	whereField := exampleWhereField(fields)
	sectionArg := formatSectionArg(exampleSectionName(cfg))

	bindingFields := "id,title,status"
	if hasModality {
		bindingFields = "id,modality,title,status"
	}

	var hint string
	switch category {
	case shellCmdFrontmatter:
		if kind == "file" {
			ref := hintContextRef(cfg, displayPath)
			if hasSupersedes {
				hint = fmt.Sprintf("Managed DocDag document (%s) via %s: inspect frontmatter with 'docdag query --binding --fields %s' or 'docdag stats --fields', or read a section with 'docdag context %s --section %s'.",
					displayPath, cmdName, bindingFields, ref, sectionArg)
			} else {
				hint = fmt.Sprintf("Managed DocDag document (%s) via %s: inspect frontmatter with 'docdag stats --fields' or 'docdag query %s --fields id,title,status', or read a section with 'docdag context %s --section %s'.",
					displayPath, cmdName, ref, ref, sectionArg)
			}
		} else {
			if hasSupersedes {
				hint = fmt.Sprintf("Managed DocDag directory (%s) via %s: inspect frontmatter with 'docdag query --binding --fields %s' or 'docdag stats --fields' instead of scanning files.",
					displayPath, cmdName, bindingFields)
			} else {
				hint = fmt.Sprintf("Managed DocDag directory (%s) via %s: inspect frontmatter with 'docdag stats --fields' or 'docdag context <ref> --section %s' instead of scanning files.",
					displayPath, cmdName, sectionArg)
			}
		}
	case shellCmdSearch:
		if kind == "file" {
			ref := hintContextRef(cfg, displayPath)
			hint = fmt.Sprintf("Managed DocDag document (%s) via %s: run 'docdag context %s' (supersession status, neighbors, and Decision) or 'docdag context %s --section %s' for a full section (tables/lists).",
				displayPath, cmdName, ref, ref, sectionArg)
		} else if hasSupersedes {
			hint = fmt.Sprintf("Managed DocDag directory (%s) via %s: prefer 'docdag query --binding --fields %s' (active records) or 'docdag context <ref> --section %s' over grepping managed docs directly.",
				displayPath, cmdName, bindingFields, sectionArg)
		} else {
			hint = fmt.Sprintf("Managed DocDag directory (%s) via %s: prefer 'docdag context <ref> --section %s' or 'docdag query <ref> --fields id,title,status' over grepping managed docs directly.",
				displayPath, cmdName, sectionArg)
		}
	case shellCmdList:
		if hasSupersedes {
			hint = fmt.Sprintf("Managed DocDag directory (%s) via %s: prefer 'docdag query --binding --fields %s' or 'docdag stats' over listing managed files directly.",
				displayPath, cmdName, bindingFields)
		} else {
			hint = fmt.Sprintf("Managed DocDag directory (%s) via %s: prefer 'docdag stats --fields' or 'docdag context <ref>' over listing managed files directly.",
				displayPath, cmdName)
		}
	default: // shellCmdRead
		if kind == "file" {
			ref := hintContextRef(cfg, displayPath)
			hint = fmt.Sprintf("Managed DocDag document (%s) via %s: run 'docdag context %s' (supersession status, neighbors, and Decision) or 'docdag context %s --section %s' for a full section instead of raw file reads.",
				displayPath, cmdName, ref, ref, sectionArg)
		} else if hasSupersedes {
			hint = fmt.Sprintf("Managed DocDag directory (%s) via %s: prefer 'docdag query --binding --fields %s' or 'docdag context <ref> --section %s' over reading managed files directly.",
				displayPath, cmdName, bindingFields, sectionArg)
		} else {
			hint = fmt.Sprintf("Managed DocDag directory (%s) via %s: prefer 'docdag context <ref> --section %s' over reading managed files directly.",
				displayPath, cmdName, sectionArg)
		}
	}

	if whereField != "" {
		hint += fmt.Sprintf("\nFilter by declared fields with --where %s=contains:<val>.", whereField)
	}

	return render.PrimeHint{
		Managed: true,
		Kind:    kind,
		Path:    displayPath,
		Command: cmdName,
		Hint:    hint,
	}
}

// splitShellSegments tokenizes a shell command line into segments split on
// unquoted control operators (|, ||, &&, ;, &, newline, subshell parens, and
// unquoted command-substitution delimiters).
func splitShellSegments(input string) [][]shellToken {
	var (
		segments [][]shellToken
		curSeg   []shellToken
		curWord  strings.Builder
		hasWord  bool
		inSingle bool
		inDouble bool
	)

	flushWord := func() {
		if hasWord {
			curSeg = append(curSeg, shellToken{value: curWord.String()})
			curWord.Reset()
			hasWord = false
		}
	}
	flushSeg := func() {
		flushWord()
		if len(curSeg) > 0 {
			segments = append(segments, curSeg)
			curSeg = nil
		}
	}

	for i := 0; i < len(input); i++ {
		c := input[i]
		if inSingle {
			if c == '\'' {
				inSingle = false
			} else {
				curWord.WriteByte(c)
			}
			hasWord = true
			continue
		}
		if inDouble {
			if c == '\\' && i+1 < len(input) {
				next := input[i+1]
				if next == '"' || next == '\\' || next == '$' || next == '`' {
					curWord.WriteByte(next)
					i++
					hasWord = true
					continue
				}
			}
			if c == '"' {
				inDouble = false
			} else {
				curWord.WriteByte(c)
			}
			hasWord = true
			continue
		}

		switch c {
		case '\\':
			if i+1 < len(input) {
				i++
				if input[i] != '\n' {
					curWord.WriteByte(input[i])
					hasWord = true
				}
			}
		case '\'':
			inSingle = true
			hasWord = true
		case '"':
			inDouble = true
			hasWord = true
		case ' ', '\t', '\r':
			flushWord()
		case '\n', ';', '(', ')', '`':
			flushSeg()
		case '$':
			if i+1 < len(input) && input[i+1] == '(' {
				i++
				flushSeg()
			} else {
				curWord.WriteByte(c)
				hasWord = true
			}
		case '|':
			if i+1 < len(input) && input[i+1] == '|' {
				i++
			}
			flushSeg()
		case '&':
			if i+1 < len(input) && input[i+1] == '>' {
				flushWord()
				curSeg = append(curSeg, shellToken{value: "&>", op: true})
				i++
			} else if i+1 < len(input) && input[i+1] == '&' {
				i++
				flushSeg()
			} else {
				flushSeg()
			}
		case '>', '<':
			// Keep an fd prefix like "2>" attached to the redirect operator
			// when the word accumulated so far is all ASCII digits.
			fdPrefix := ""
			if hasWord && isAllDigits(curWord.String()) {
				fdPrefix = curWord.String()
				curWord.Reset()
				hasWord = false
			} else {
				flushWord()
			}
			op := string(c)
			if i+1 < len(input) && input[i+1] == c {
				op += string(c)
				i++
				if c == '<' && i+1 < len(input) && input[i+1] == '<' {
					op += "<"
					i++
				}
			} else if i+1 < len(input) && input[i+1] == '&' {
				op += "&"
				i++
			}
			curSeg = append(curSeg, shellToken{value: fdPrefix + op, op: true})
		default:
			curWord.WriteByte(c)
			hasWord = true
		}
	}
	flushSeg()
	return segments
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func stripRedirectionsAndPrefixes(seg []shellToken) (words []string, readRedirects []string) {
	for i := 0; i < len(seg); i++ {
		tok := seg[i]
		if tok.op {
			// Skip the redirection target word when one follows; capture plain
			// input redirections ("<" or "0<") as read candidates.
			isReadRedir := tok.value == "<" || tok.value == "0<"
			if i+1 < len(seg) && !seg[i+1].op {
				if isReadRedir {
					readRedirects = append(readRedirects, seg[i+1].value)
				}
				i++
			}
			continue
		}
		words = append(words, tok.value)
	}

	// Strip leading shell keywords, command wrappers, and KEY=VAL env prefixes.
	for len(words) > 0 {
		w := words[0]
		if isShellKeywordPrefix(w) || isEnvAssignment(w) {
			words = words[1:]
			continue
		}
		if w == "env" {
			words = words[1:]
			for len(words) > 0 && (strings.HasPrefix(words[0], "-") || isEnvAssignment(words[0])) {
				words = words[1:]
			}
			continue
		}
		if w == "command" || w == "builtin" || w == "time" || w == "nice" || w == "nohup" {
			words = words[1:]
			for len(words) > 0 && strings.HasPrefix(words[0], "-") {
				words = words[1:]
			}
			continue
		}
		break
	}
	return words, readRedirects
}

func isShellKeywordPrefix(w string) bool {
	switch w {
	case "then", "do", "else", "elif", "if", "while", "until", "!", "done", "fi":
		return true
	}
	return false
}

func isEnvAssignment(w string) bool {
	eq := strings.IndexByte(w, '=')
	if eq <= 0 {
		return false
	}
	for i := 0; i < eq; i++ {
		c := w[i]
		isLetter := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_'
		isDigit := c >= '0' && c <= '9'
		if i == 0 && !isLetter {
			return false
		}
		if !isLetter && !isDigit {
			return false
		}
	}
	return true
}

func stepWorkDir(workDir, root string, args []string) string {
	for _, a := range args {
		if a == "--" {
			continue
		}
		if strings.HasPrefix(a, "-") || a == "" {
			return workDir
		}
		if strings.HasPrefix(a, "~") {
			return root
		}
		if filepath.IsAbs(a) {
			return filepath.Clean(a)
		}
		return filepath.Clean(filepath.Join(workDir, a))
	}
	return root
}

func expandLoopVars(candidates []string, loopVars map[string][]string) []string {
	if len(loopVars) == 0 {
		return candidates
	}
	out := make([]string, 0, len(candidates))
	for _, c := range candidates {
		if vals, ok := loopVars[c]; ok {
			out = append(out, vals...)
			continue
		}
		out = append(out, c)
	}
	return out
}

func extractInspectPaths(cmdName string, args, readRedirects []string) []string {
	switch cmdName {
	case "grep", "egrep", "fgrep", "rg", "ag", "ack", "ug", "ugrep":
		return extractSearchPaths(args, readRedirects)
	case "sed":
		return extractSedPaths(args, readRedirects)
	case "awk", "gawk", "mawk":
		return extractAwkPaths(args, readRedirects)
	case "find":
		return extractFindPaths(args)
	default:
		return extractSimplePaths(cmdName, args, readRedirects)
	}
}

func extractSearchPaths(args, readRedirects []string) []string {
	var (
		positionals []string
		globPaths   []string
		hasPattern  bool
		endOfFlags  bool
	)
	for i := 0; i < len(args); i++ {
		a := args[i]
		if endOfFlags {
			positionals = append(positionals, a)
			continue
		}
		if a == "--" {
			endOfFlags = true
			continue
		}
		if strings.HasPrefix(a, "--") {
			if name, val, hasEq := strings.Cut(a, "="); hasEq {
				switch name {
				case "--regexp", "--file":
					hasPattern = true
				case "--glob", "--iglob":
					globPaths = append(globPaths, val)
				}
				continue
			}
			switch a {
			case "--regexp", "--file":
				hasPattern = true
				i++
			case "--glob", "--iglob":
				if i+1 < len(args) {
					globPaths = append(globPaths, args[i+1])
					i++
				}
			case "--max-count", "--after-context", "--before-context", "--context",
				"--type", "--type-not", "--color", "--colour", "--binary-files",
				"--directories", "--devices", "--include", "--exclude", "--exclude-dir",
				"--label", "--threads", "--max-depth", "--sort", "--sortr", "--encoding":
				i++
			}
			continue
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			switch a {
			case "-e", "-f":
				hasPattern = true
				i++
			case "-g":
				if i+1 < len(args) {
					globPaths = append(globPaths, args[i+1])
					i++
				}
			case "-m", "-A", "-B", "-C", "-t", "-T", "-d", "-D", "-j":
				i++
			default:
				// Combined short option such as -ePAT, -gGLOB, or -ne PAT.
				if strings.HasPrefix(a, "-e") || strings.HasPrefix(a, "-f") {
					hasPattern = true
				} else if strings.HasPrefix(a, "-g") {
					globPaths = append(globPaths, a[2:])
				} else if last := a[len(a)-1]; last == 'e' || last == 'f' {
					hasPattern = true
					i++
				}
			}
			continue
		}
		positionals = append(positionals, a)
	}

	var paths []string
	if hasPattern {
		paths = append(paths, positionals...)
	} else if len(positionals) > 1 {
		paths = append(paths, positionals[1:]...)
	}
	paths = append(paths, globPaths...)
	paths = append(paths, readRedirects...)
	return paths
}

func extractSedPaths(args, readRedirects []string) []string {
	var (
		positionals []string
		hasScript   bool
		endOfFlags  bool
	)
	for i := 0; i < len(args); i++ {
		a := args[i]
		if endOfFlags {
			positionals = append(positionals, a)
			continue
		}
		if a == "--" {
			endOfFlags = true
			continue
		}
		if strings.HasPrefix(a, "--") {
			if a == "--in-place" || strings.HasPrefix(a, "--in-place=") {
				// In-place edit, not a read.
				return nil
			}
			if a == "--expression" || a == "--file" {
				hasScript = true
				i++
			} else if strings.HasPrefix(a, "--expression=") || strings.HasPrefix(a, "--file=") {
				hasScript = true
			}
			continue
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			if a == "-e" || a == "-f" {
				hasScript = true
				i++
				continue
			}
			if strings.HasPrefix(a, "-e") || strings.HasPrefix(a, "-f") {
				hasScript = true
				continue
			}
			if strings.ContainsRune(a[1:], 'i') {
				// In-place edit (-i, -i.bak, -ni, etc.), not a read.
				return nil
			}
			if last := a[len(a)-1]; last == 'e' || last == 'f' {
				hasScript = true
				i++
			}
			continue
		}
		positionals = append(positionals, a)
	}

	var paths []string
	if hasScript {
		paths = append(paths, positionals...)
	} else if len(positionals) > 1 {
		paths = append(paths, positionals[1:]...)
	}
	paths = append(paths, readRedirects...)
	return paths
}

func extractAwkPaths(args, readRedirects []string) []string {
	var (
		positionals []string
		hasProgram  bool
		endOfFlags  bool
	)
	for i := 0; i < len(args); i++ {
		a := args[i]
		if endOfFlags {
			positionals = append(positionals, a)
			continue
		}
		if a == "--" {
			endOfFlags = true
			continue
		}
		if strings.HasPrefix(a, "--") {
			if a == "--file" {
				hasProgram = true
				i++
			} else if strings.HasPrefix(a, "--file=") {
				hasProgram = true
			} else if a == "--field-separator" || a == "--assign" {
				i++
			}
			continue
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			switch a {
			case "-f":
				hasProgram = true
				i++
			case "-F", "-v":
				i++
			default:
				if strings.HasPrefix(a, "-f") {
					hasProgram = true
				}
			}
			continue
		}
		positionals = append(positionals, a)
	}

	var paths []string
	if hasProgram {
		paths = append(paths, positionals...)
	} else if len(positionals) > 1 {
		paths = append(paths, positionals[1:]...)
	}
	paths = append(paths, readRedirects...)
	return paths
}

func extractFindPaths(args []string) []string {
	var paths []string
	for _, a := range args {
		if a == "-H" || a == "-L" || a == "-P" {
			continue
		}
		if strings.HasPrefix(a, "-") || a == "!" || a == "(" {
			break
		}
		paths = append(paths, a)
	}
	return paths
}

func extractSimplePaths(cmdName string, args, readRedirects []string) []string {
	var (
		paths      []string
		endOfFlags bool
	)
	for i := 0; i < len(args); i++ {
		a := args[i]
		if endOfFlags {
			paths = append(paths, a)
			continue
		}
		if a == "--" {
			endOfFlags = true
			continue
		}
		if strings.HasPrefix(a, "--") {
			if name, val, hasEq := strings.Cut(a, "="); hasEq {
				if (cmdName == "fd" || cmdName == "fdfind") && name == "--search-path" {
					paths = append(paths, val)
				}
				continue
			}
			if (cmdName == "fd" || cmdName == "fdfind") && a == "--search-path" {
				if i+1 < len(args) {
					paths = append(paths, args[i+1])
					i++
				}
				continue
			}
			if simpleFlagTakesValue(cmdName, a) {
				i++
			}
			continue
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			if simpleFlagTakesValue(cmdName, a) {
				i++
			}
			continue
		}
		paths = append(paths, a)
	}
	paths = append(paths, readRedirects...)
	return paths
}

func simpleFlagTakesValue(cmdName, flag string) bool {
	switch cmdName {
	case "head":
		return flag == "-n" || flag == "-c" || flag == "--lines" || flag == "--bytes"
	case "tail":
		return flag == "-n" || flag == "-c" || flag == "-s" ||
			flag == "--lines" || flag == "--bytes" || flag == "--sleep-interval" || flag == "--pid"
	case "cut":
		return flag == "-d" || flag == "-f" || flag == "-b" || flag == "-c" ||
			flag == "--delimiter" || flag == "--fields" || flag == "--bytes" ||
			flag == "--characters" || flag == "--output-delimiter"
	case "bat", "batcat":
		return flag == "-l" || flag == "-r" || flag == "--language" || flag == "--line-range" ||
			flag == "--style" || flag == "--theme" || flag == "--color" || flag == "--pager" || flag == "--tabs"
	case "nl":
		return flag == "-b" || flag == "-d" || flag == "-f" || flag == "-h" ||
			flag == "-i" || flag == "-l" || flag == "-n" || flag == "-s" || flag == "-v" || flag == "-w"
	case "tree":
		return flag == "-L" || flag == "-P" || flag == "-I" || flag == "-o"
	case "ls", "exa", "eza":
		return flag == "-I" || flag == "-T" || flag == "-w" || flag == "--sort" || flag == "--color" || flag == "--ignore"
	case "fd", "fdfind":
		return flag == "-d" || flag == "-t" || flag == "-e" || flag == "-E" || flag == "-c" || flag == "-j" ||
			flag == "--max-depth" || flag == "--type" || flag == "--extension" || flag == "--exclude" ||
			flag == "--color" || flag == "--threads"
	case "stat":
		return flag == "-c" || flag == "-f" || flag == "--format" || flag == "--printf"
	default:
		return false
	}
}

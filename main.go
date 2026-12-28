package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type lintIssue struct {
	file string
	line int
	kind string
	msg  string
}

type definitionLocation struct {
	file string
	line int
}

type referenceUse struct {
	file     string
	line     int
	defTypes []string
	id       string
}

var (
	scriptsRoot      = "."
	scriptExtensions = []string{".scp"}
	ignoredDirs      = map[string]bool{
		".git":    true,
		"backups": true,
		"backup":  true,
		"trash":   true,
		".github": true,
	}

	refDefTypes = map[string][]string{
		"I":     {"ITEMDEF"},
		"C":     {"CHARDEF"},
		"SPAWN": {"SPAWN"},
		"T":     {"TYPEDEF"},
		"S":     {"SPELL"},
		"R":     {"REGIONTYPE", "AREADEF"},
		"E":     {"EVENTS"},
		"M":     {"MENU"},
		"D":     {"DIALOG"},
		"F":     {"FUNCTION"},
	}

	templateItemDefTypes      = []string{"ITEMDEF", "TEMPLATE"}
	templateContainerDefTypes = []string{"ITEMDEF"}

	// knownSections mirrors the section names accepted by Source-X.
	knownSections = toSet(
		"ACCOUNT", "ADVANCE", "AREA", "AREADEF", "BLOCKIP", "BOOK", "CHAMPION", "CHARDEF", "COMMENT",
		"DEFMESSAGE", "DEFNAME", "DIALOG", "EVENTS", "FAME", "FUNCTION", "GLOBALS", "GMPAGE", "ITEMDEF",
		"KARMA", "KRDIALOGLIST", "LIST", "MENU", "MOONGATES", "MULTIDEF", "NAMES", "NEWBIE", "NOTOTITLES",
		"OBSCENE", "PLEVEL", "REGIONRESOURCE", "REGIONTYPE", "RESDEFNAME", "RES_RESDEFNAME", "RESOURCELIST",
		"RESOURCES", "ROOM", "ROOMDEF", "RUNES", "SCROLL", "SECTOR", "SERVERS", "SKILL", "SKILLCLASS",
		"SKILLMENU", "SPAWN", "SPEECH", "SPELL", "SPHERE", "SPHERECRYPT", "STARTS", "STAT", "TELEPORTERS",
		"TEMPLATE", "TIMERF", "TIP", "TYPEDEF", "TYPEDEFS", "WC", "WEBPAGE", "WI", "WORLDCHAR", "WORLDITEM",
		"WORLDLISTS", "WORLDSCRIPT", "WORLDVARS", "WS",
	)

	// textSections hold free text or plain lists instead of script code.
	textSections = toSet(
		"BLOCKIP", "BOOK", "COMMENT", "DEFMESSAGE", "GMPAGE", "NAMES", "NOTOTITLES", "OBSCENE",
		"RESOURCES", "RUNES", "SCROLL", "SERVERS", "STARTS", "TIP",
	)

	trackDefTypes = map[string]bool{
		"ITEMDEF":    true,
		"CHARDEF":    true,
		"EVENTS":     true,
		"FUNCTION":   true,
		"REGIONTYPE": true,
		"AREADEF":    true,
		"DIALOG":     true,
		"MENU":       true,
		"ROOMDEF":    true,
		"SKILL":      true,
		"SKILLCLASS": true,
		"SKILLMENU":  true,
		"SPAWN":      true,
		"SPELL":      true,
		"TYPEDEF":    true,
		"TEMPLATE":   true,
		"MULTIDEF":   true,

		"CHAMPION":       true,
		"NAMES":          true,
		"REGIONRESOURCE": true,
		"SPEECH":         true,
		"WEBPAGE":        true,
	}

	textKeywords = toSet(
		"SAY", "SAYU", "SAYUA", "EMOTE", "BARK", "MSG", "MESSAGE", "MESSAGEUA",
		"SMSG", "SMSGL", "SMSGLEX", "SMSGU",
		"SYSMESSAGE", "SYSMESSAGEF", "SYSMESSAGELOC", "SYSMESSAGELOCEX", "SYSMESSAGEUA",
		"PROMPTCONSOLE", "PROMPTCONSOLEU", "WEBLINK", "LOG", "WRITE", "WRITEFILE", "WRITELINE",
		"TITLE", "NAME", "DESC", "DESCRIPTION", "GROUP", "AUTHOR",
	)

	// dataMemberPrefixes are storage accessors whose members are tag/var/local
	// names, not references to definitions. An identifier written as
	// TAG0.spawn_array or VAR.f_validate must not be treated as a SPAWN/FUNCTION
	// reference.
	// DEF0/RESDEF0 are included because they explicitly allow undefined names.
	dataMemberPrefixes = toSet(
		"TAG", "TAG0", "DTAG", "DTAG0", "CTAG", "CTAG0", "DCTAG", "DCTAG0",
		"VAR", "VAR0", "DVAR", "DVAR0", "LOCAL", "DLOCAL", "FLOAT", "LIST",
		"DB", "LDB", "MDB", "DEF0", "RESDEF0",
	)

	missingArgMessages = map[string]string{
		"WHILE":    "LOGIC: WHILE missing condition",
		"FOR":      "LOGIC: FOR missing expression",
		"DORAND":   "LOGIC: DORAND missing line count",
		"DOSWITCH": "LOGIC: DOSWITCH missing line number",
	}

	forArgTokens = map[string]bool{
		"FORCHARS":          true,
		"FORITEMS":          true,
		"FOROBJS":           true,
		"FORCONT":           true,
		"FORCONTID":         true,
		"FORCONTTYPE":       true,
		"FORINSTANCES":      true,
		"FORCHARLAYER":      true,
		"FORCHARMEMORYTYPE": true,
		"FORTIMERF":         true,
	}

	blockStartToEnd = map[string]string{
		"IF":                "ENDIF",
		"WHILE":             "ENDWHILE",
		"FOR":               "ENDFOR",
		"FORCHARS":          "ENDFOR",
		"FORCHARMEMORYTYPE": "ENDFOR",
		"FORCONTTYPE":       "ENDFOR",
		"FORCHARLAYER":      "ENDFOR",
		"FORCLIENTS":        "ENDFOR",
		"FORITEMS":          "ENDFOR",
		"FOROBJS":           "ENDFOR",
		"FORCONT":           "ENDFOR",
		"FORCONTID":         "ENDFOR",
		"FORPLAYERS":        "ENDFOR",
		"FORINSTANCES":      "ENDFOR",
		"FORTIMERF":         "ENDFOR",
		"DORAND":            "ENDDO",
		"DOSWITCH":          "ENDDO",
		"DOSELECT":          "ENDDO",
		"BEGIN":             "END",
	}

	templateItemKeys = toSet("ITEM", "ITEMNEWBIE", "BUY", "SELL")
)

func main() {
	defLocations := make(map[string]definitionLocation)
	defnameLocations := make(map[string]definitionLocation)
	idLocations := make(map[string]definitionLocation)
	var refUses []referenceUse
	var issues []lintIssue

	scannedFiles := 0
	fmt.Println("=== SPHERE SCP LINT (Go Action) ===")

	err := filepath.WalkDir(scriptsRoot, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			issues = append(issues, lintIssue{file: toRelative(path), line: 1, kind: "CRITICAL", msg: walkErr.Error()})
			return nil
		}
		if d.IsDir() {
			if ignoredDirs[strings.ToLower(d.Name())] {
				return filepath.SkipDir
			}
			return nil
		}
		if !hasExtension(path, scriptExtensions) {
			return nil
		}
		scannedFiles++

		issues = append(issues, lintScriptFile(path, defLocations, defnameLocations, idLocations, &refUses)...)
		return nil
	})
	if err != nil {
		issues = append(issues, lintIssue{file: scriptsRoot, line: 1, kind: "CRITICAL", msg: err.Error()})
	}

	issues = append(issues, findUndefinedReferences(refUses, defLocations, defnameLocations, idLocations)...)

	filesWithIssues := make(map[string]bool)
	out := bufio.NewWriter(os.Stdout)
	for _, issue := range issues {
		filesWithIssues[issue.file] = true
		printError(out, issue)
	}

	fmt.Fprintln(out, "---------------------------------------------")
	fmt.Fprintf(out, "Files scanned: %d\n", scannedFiles)
	fmt.Fprintf(out, "Files with errors: %d\n", len(filesWithIssues))
	fmt.Fprintf(out, "Total errors: %d\n", len(issues))
	out.Flush()

	if len(issues) > 0 {
		os.Exit(1)
	}
}

func lintScriptFile(path string, defIndex map[string]definitionLocation, defnameIndex map[string]definitionLocation, idIndex map[string]definitionLocation, references *[]referenceUse) []lintIssue {
	var issues []lintIssue
	var stack []blockState
	inTextBlock := false
	inTrigger := false
	foundEOF := false
	section := ""

	rel := toRelative(path)

	data, err := os.ReadFile(path)
	if err != nil {
		return []lintIssue{{file: rel, line: 1, kind: "CRITICAL", msg: err.Error()}}
	}

	rest := strings.TrimPrefix(string(data), "\ufeff")
	lineNum := 0

	for rest != "" {
		var raw string
		raw, rest, _ = strings.Cut(rest, "\n")
		lineNum++
		cleaned := cleanLine(raw)
		if cleaned == "" {
			continue
		}

		// Sphere stops reading the file at [EOF].
		if foundEOF {
			if strings.EqualFold(cleaned, "[EOF]") {
				continue
			}
			issues = appendError(issues, rel, lineNum, "CRITICAL", "CRITICAL: text found after [EOF].")
			break
		}

		isHeader := cleaned[0] == '['
		if inTextBlock && (!isHeader || hasLeadingWhitespace(raw)) {
			continue
		}

		if isHeader {
			name, args, trailing, closed := parseHeader(cleaned)
			if !closed {
				issues = appendError(issues, rel, lineNum, "SYNTAX", "SYNTAX: brackets -> unclosed: [")
			}
			if name == "EOF" {
				foundEOF = true
				if trailing != "" {
					issues = appendError(issues, rel, lineNum, "CRITICAL", "CRITICAL: text found after [EOF].")
				}
				continue
			}

			issues = appendUnclosedStackErrors(issues, stack, rel, lineNum, " before new section.", false)
			stack = nil
			section = name
			inTrigger = false
			inTextBlock = textSections[name] || (name == "DIALOG" && dialogPart(args) == "TEXT")
			if !knownSections[name] {
				issues = appendError(issues, rel, lineNum, "SYNTAX", fmt.Sprintf("SYNTAX: unknown section '%s'", name))
				inTextBlock = true
			}
			if trackDefTypes[name] {
				issues = recordDefinition(issues, name, args, rel, lineNum, defIndex, idIndex)
			}
			continue
		}

		key, args, isAssignment := splitKey(cleaned)
		upperKey := strings.ToUpper(key)

		if upperKey == "ON" && isAssignment && args != "" {
			issues = appendUnclosedStackErrors(issues, stack, rel, lineNum, " before new trigger.", false)
			stack = nil
			inTrigger = true
			if section == "MENU" || section == "SKILLMENU" {
				collectReferenceUses(firstField(args), rel, lineNum, false, references)
			}
			continue
		}

		if isDefnameSection(section) {
			recordDefName(defnameIndex, key, rel, lineNum)
		}

		if upperKey == "DEFNAME" || upperKey == "DEFNAME2" {
			if name := strings.ToUpper(firstField(args)); name != "" {
				recordDefName(defnameIndex, name, rel, lineNum)
				if !inTrigger && (section == "ITEMDEF" || section == "CHARDEF" || section == "TEMPLATE") {
					defKey := section + " " + name
					if _, ok := defIndex[defKey]; !ok {
						defIndex[defKey] = definitionLocation{file: rel, line: lineNum}
					}
				}
			}
		}

		if isTextKeyword(key) {
			collectReferenceUses(cleaned, rel, lineNum, true, references)
			continue
		}

		if bracketErr := checkBrackets(cleaned); bracketErr != "" {
			issues = appendError(issues, rel, lineNum, "SYNTAX", "SYNTAX: brackets -> "+bracketErr)
		}

		if keyword, _, ok := strings.Cut(upperKey, "("); ok && isConditionKeyword(keyword) {
			issues = appendError(issues, rel, lineNum, "SYNTAX", fmt.Sprintf("SYNTAX: missing space after '%s'", keyword))
			upperKey, args, isAssignment = keyword, cleaned[len(keyword):], false
		}

		if !isAssignment {
			issues, stack = checkFlowControl(issues, stack, upperKey, args, rel, lineNum)
		}

		if section == "TEMPLATE" {
			issues = append(issues, validateTemplateLine(upperKey, args, isAssignment, rel, lineNum)...)
			collectTemplateReferences(upperKey, args, rel, lineNum, references)
		}
		if !isAliasSection(section) {
			collectReferenceUses(cleaned, rel, lineNum, false, references)
		}
	}

	if lineNum == 0 {
		lineNum = 1
	}
	if !foundEOF {
		issues = appendError(issues, rel, lineNum, "CRITICAL", "CRITICAL: missing [EOF] at end of file.")
	}

	return appendUnclosedStackErrors(issues, stack, rel, lineNum, ".", true)
}

func checkFlowControl(issues []lintIssue, stack []blockState, keyword, args, rel string, lineNum int) ([]lintIssue, []blockState) {
	switch keyword {
	case "DORAN":
		issues = appendError(issues, rel, lineNum, "TYPO", "TYPO: 'DORAN' found. Did you mean 'DORAND'?")
	case "EN":
		issues = appendError(issues, rel, lineNum, "TYPO", "TYPO: 'EN' found. Did you mean 'END', 'ENDDO', or 'ENDIF'?")
	case "ENDO", "ENDOR":
		issues = appendError(issues, rel, lineNum, "TYPO", fmt.Sprintf("TYPO: '%s' found. Did you mean 'ENDDO'?", keyword))
	case "IF", "ELIF", "ELSEIF":
		if args == "" {
			issues = appendError(issues, rel, lineNum, "LOGIC", fmt.Sprintf("LOGIC: empty '%s' statement.", keyword))
		}
	case "ELSE":
		if next, _, _ := splitKey(args); strings.EqualFold(next, "IF") || hasPrefixFold(next, "IF(") {
			issues = appendError(issues, rel, lineNum, "LOGIC", "LOGIC: 'ELSE IF' ignores its condition. Did you mean 'ELSEIF'?")
		}
	}

	if args == "" {
		if msg, ok := missingArgMessages[keyword]; ok {
			issues = appendError(issues, rel, lineNum, "LOGIC", msg)
		} else if forArgTokens[keyword] {
			issues = appendError(issues, rel, lineNum, "LOGIC", fmt.Sprintf("LOGIC: %s missing argument", keyword))
		}
	}

	if endToken := normalizeEndToken(keyword); endToken != "" {
		if len(stack) == 0 {
			return appendError(issues, rel, lineNum, "BLOCK", fmt.Sprintf("BLOCK: '%s' without opening block.", keyword)), stack
		}
		last := stack[len(stack)-1]
		if expected := blockStartToEnd[last.typ]; !closesBlock(last.typ, endToken) {
			issues = appendError(issues, rel, lineNum, "BLOCK", fmt.Sprintf("BLOCK: mismatch. '%s' closed by '%s' (expected %s).", last.typ, keyword, expected))
		}
		return issues, stack[:len(stack)-1]
	}

	if keyword == "ELSE" || keyword == "ELIF" || keyword == "ELSEIF" {
		if len(stack) == 0 || stack[len(stack)-1].typ != "IF" {
			issues = appendError(issues, rel, lineNum, "BLOCK", fmt.Sprintf("BLOCK: '%s' without matching IF.", keyword))
		}
		return issues, stack
	}

	if blockStartToEnd[keyword] != "" {
		stack = append(stack, blockState{typ: keyword, line: lineNum})
	}
	return issues, stack
}

func recordDefinition(issues []lintIssue, defType, args, rel string, lineNum int, defIndex, idIndex map[string]definitionLocation) []lintIssue {
	fields := strings.Fields(strings.ToUpper(args))
	if len(fields) == 0 {
		return issues
	}
	id := fields[0]
	recordIdentifier(idIndex, id, rel, lineNum)

	suffix := ""
	switch defType {
	case "DIALOG":
		if part := dialogPart(args); part != "" {
			suffix = " " + part
		}
	case "REGIONTYPE":
		// The same region type can be defined once per landtile type.
		if len(fields) > 1 {
			suffix = " " + fields[1]
		}
	}

	key := defType + " " + normalizeID(id) + suffix
	if prev, ok := defIndex[key]; ok {
		return appendError(issues, rel, lineNum, "DUPLICATE",
			fmt.Sprintf("DUPLICATE: '%s %s%s' already defined at %s:%d.", defType, id, suffix, prev.file, prev.line))
	}
	defIndex[key] = definitionLocation{file: rel, line: lineNum}
	return issues
}

// normalizeID makes equivalent numeric IDs comparable: a leading 0 means hexadecimal in Sphere.
func normalizeID(id string) string {
	if id[0] < '0' || id[0] > '9' {
		return id
	}
	base := 10
	if id[0] == '0' {
		base = 16
	}
	n, err := strconv.ParseUint(id, base, 64)
	if err != nil {
		return id
	}
	return "0" + strings.ToUpper(strconv.FormatUint(n, 16))
}

func dialogPart(args string) string {
	fields := strings.Fields(strings.ToUpper(args))
	if len(fields) > 1 && (fields[1] == "TEXT" || fields[1] == "BUTTON" || fields[1] == "PREBUTTON") {
		return fields[1]
	}
	return ""
}

func parseHeader(line string) (name, args, trailing string, closed bool) {
	inner, trailing, closed := strings.Cut(line[1:], "]")
	name, args, _ = splitKey(inner)
	return strings.ToUpper(name), args, strings.TrimSpace(trailing), closed
}

// splitKey splits a line into key and arguments using the same separators as Sphere.
func splitKey(line string) (key, args string, isAssignment bool) {
	line = strings.TrimSpace(line)
	i := strings.IndexAny(line, "=, \t")
	if i < 0 {
		return line, "", false
	}
	key = line[:i]
	args = strings.TrimLeft(line[i:], " \t")
	if args[0] == '=' || args[0] == ',' {
		isAssignment = args[0] == '='
		args = strings.TrimSpace(args[1:])
	}
	return key, args, isAssignment
}

type blockState struct {
	typ  string
	line int
}

func hasExtension(path string, exts []string) bool {
	for _, ext := range exts {
		if strings.HasSuffix(strings.ToLower(path), ext) {
			return true
		}
	}
	return false
}

func cleanLine(line string) string {
	for start := 0; ; {
		idx := strings.Index(line[start:], "//")
		if idx < 0 {
			break
		}
		idx += start
		if idx == 0 || line[idx-1] != ':' {
			line = line[:idx]
			break
		}
		// "://" belongs to a URL, not to a comment.
		start = idx + 2
	}
	return strings.TrimSpace(line)
}

func hasLeadingWhitespace(line string) bool {
	if line == "" {
		return false
	}
	return line[0] == ' ' || line[0] == '\t'
}

func normalizeEndToken(token string) string {
	switch token {
	case "ENDIF", "ENDWHILE", "ENDFOR", "ENDDO", "ENDRAND", "ENDSWITCH", "END":
		return token
	case "ENDO", "ENDOR":
		return "ENDDO"
	default:
		return ""
	}
}

func closesBlock(start, end string) bool {
	return end == blockStartToEnd[start] ||
		(start == "DORAND" && end == "ENDRAND") ||
		(start == "DOSWITCH" && end == "ENDSWITCH")
}

func isConditionKeyword(keyword string) bool {
	return keyword == "IF" || keyword == "ELIF" || keyword == "ELSEIF" || keyword == "WHILE"
}

// checkBrackets validates that (), [] and {} are balanced on a line.
//
// It deliberately ignores '<' and '>'. In Sphere script those characters are
// overloaded: they delimit template expressions (<SRC.NAME>) but are also the
// greater/less-than comparison operators, and both forms are freely nested and
// mixed (e.g. <eval <tag0.ra> + 10> <= 24). There is no reliable local rule to
// tell a closing '>' from a comparison, so any attempt to match them produces
// far more false positives than genuine catches. The parentheses/brackets
// inside a valid template expression are themselves balanced, so counting them
// blindly across the whole line is both simpler and correct.
func checkBrackets(line string) string {
	var buf [16]byte
	stack := buf[:0]
	for i := 0; i < len(line); i++ {
		ch := line[i]
		var open byte
		switch ch {
		case '(', '[', '{':
			stack = append(stack, ch)
			continue
		case ')':
			open = '('
		case ']':
			open = '['
		case '}':
			open = '{'
		default:
			continue
		}
		if len(stack) == 0 {
			return fmt.Sprintf("unexpected closing '%c'", ch)
		}
		if last := stack[len(stack)-1]; last != open {
			return fmt.Sprintf("expected closing for '%c' but found '%c'", last, ch)
		}
		stack = stack[:len(stack)-1]
	}
	if len(stack) > 0 {
		return "unclosed: " + strings.Join(strings.Split(string(stack), ""), ", ")
	}
	return ""
}

func printError(w io.Writer, e lintIssue) {
	if e.line <= 0 {
		e.line = 1
	}
	if isGitHubActions() {
		msg := e.msg
		if e.file != "" {
			msg = fmt.Sprintf("%s:%d: %s", e.file, e.line, msg)
		}
		fmt.Fprintf(w, "::error file=%s,line=%d::%s\n", annotationPropertyEscaper.Replace(e.file), e.line, annotationEscaper.Replace(msg))
		return
	}
	if e.file != "" {
		fmt.Fprintf(w, "ERROR %s:%d: %s\n", e.file, e.line, e.msg)
		return
	}
	fmt.Fprintf(w, "ERROR %s\n", e.msg)
}

func isGitHubActions() bool {
	return os.Getenv("GITHUB_ACTIONS") == "true"
}

var (
	annotationEscaper         = strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A")
	annotationPropertyEscaper = strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A", ":", "%3A", ",", "%2C")
)

func toRelative(path string) string {
	rel, err := filepath.Rel(scriptsRoot, path)
	if err != nil {
		return path
	}
	if rel == "." {
		return path
	}
	return filepath.ToSlash(rel)
}

func appendUnclosedStackErrors(errors []lintIssue, stack []blockState, rel string, lineNum int, msgSuffix string, useBlockLine bool) []lintIssue {
	if len(stack) == 0 {
		return errors
	}
	for _, b := range stack {
		errLine := lineNum
		if useBlockLine {
			errLine = b.line
		}
		errors = append(errors, lintIssue{file: rel, line: errLine, kind: "BLOCK", msg: fmt.Sprintf("BLOCK: unclosed '%s' block%s", b.typ, msgSuffix)})
	}
	return errors
}

func appendError(errors []lintIssue, rel string, lineNum int, kind, msg string) []lintIssue {
	return append(errors, lintIssue{file: rel, line: lineNum, kind: kind, msg: msg})
}

func hasPrefixFold(s, prefix string) bool {
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix)
}

func toSet(values ...string) map[string]bool {
	set := make(map[string]bool, len(values))
	for _, value := range values {
		set[value] = true
	}
	return set
}

func isTextKeyword(key string) bool {
	member := key[strings.LastIndexByte(key, '.')+1:]
	return textKeywords[strings.ToUpper(member)] && !precededByDataMember(key, len(key)-len(member))
}

// nextWord returns the bounds of the next identifier at or after pos, or start == len(line) if there is none.
func nextWord(line string, pos int) (start, end int) {
	for pos < len(line) && !isWordByte(line[pos]) {
		pos++
	}
	start = pos
	for pos < len(line) && isWordByte(line[pos]) {
		pos++
	}
	return start, pos
}

// collectReferenceUses records identifiers with a known prefix (i_, c_, f_...).
// On free text lines only the <...> expressions can hold references.
func collectReferenceUses(line, file string, lineNum int, expressionsOnly bool, references *[]referenceUse) {
	if strings.IndexByte(line, '_') < 0 {
		return
	}
	depth, scanned := 0, 0
	for pos := 0; pos < len(line); {
		start, end := nextWord(line, pos)
		if start == len(line) {
			return
		}
		pos = end
		word := line[start:end]
		defTypes := referenceDefTypes(word)
		if defTypes == nil {
			continue
		}
		if expressionsOnly {
			depth = angleDepth(line[scanned:start], depth)
			scanned = start
			if depth == 0 {
				continue
			}
		}
		// i_foo_<...> is completed at runtime.
		if end < len(line) && line[end] == '<' {
			continue
		}
		if precededByDataMember(line, start) {
			continue
		}
		*references = append(*references, referenceUse{
			file:     file,
			line:     lineNum,
			defTypes: defTypes,
			id:       strings.ToUpper(word),
		})
	}
}

func referenceDefTypes(word string) []string {
	i := strings.IndexByte(word, '_')
	if i <= 0 || i == len(word)-1 || i > len("SPAWN") {
		return nil
	}
	return refDefTypes[strings.ToUpper(word[:i])]
}

func angleDepth(text string, depth int) int {
	for i := 0; i < len(text); i++ {
		if text[i] == '<' {
			depth++
		} else if text[i] == '>' && depth > 0 {
			depth--
		}
	}
	return depth
}

func collectTemplateReferences(key, value, file string, lineNum int, references *[]referenceUse) {
	var defTypes []string
	switch {
	case templateItemKeys[key]:
		defTypes = templateItemDefTypes
	case key == "CONTAINER":
		defTypes = templateContainerDefTypes
	default:
		return
	}
	// Values with <...> are resolved at runtime.
	if strings.IndexByte(value, '<') >= 0 {
		return
	}
	for _, ident := range templateIdentifiers(value) {
		if isTemplateSelectorToken(ident) {
			continue
		}
		*references = append(*references, referenceUse{
			file:     file,
			line:     lineNum,
			defTypes: defTypes,
			id:       strings.ToUpper(ident),
		})
	}
}

func validateTemplateLine(key, value string, isAssignment bool, file string, lineNum int) []lintIssue {
	if !templateItemKeys[key] && key != "CONTAINER" {
		return nil
	}
	if value == "" {
		if !isAssignment {
			return nil
		}
		return appendError(nil, file, lineNum, "LOGIC", fmt.Sprintf("LOGIC: %s missing value", key))
	}
	if key == "ITEM" || key == "CONTAINER" {
		return appendTemplateSelectorIssues(nil, file, lineNum, value)
	}
	return nil
}

func appendTemplateSelectorIssues(issues []lintIssue, file string, lineNum int, value string) []lintIssue {
	for _, msg := range validateTemplateRanges(value) {
		issues = appendError(issues, file, lineNum, "SYNTAX", msg)
	}
	for _, msg := range validateTemplateRSelectors(value) {
		issues = appendError(issues, file, lineNum, "SYNTAX", msg)
	}
	return issues
}

func validateTemplateRanges(value string) []string {
	var errors []string
	var stack []int
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '{':
			stack = append(stack, i)
		case '}':
			if len(stack) == 0 {
				continue
			}
			start := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if start+1 >= i {
				continue
			}
			segment := value[start+1 : i]
			parts := strings.Fields(segment)
			if len(parts) == 0 {
				continue
			}
			allNumeric := true
			for _, part := range parts {
				if !isAllDigits(part) {
					allNumeric = false
					break
				}
			}
			if !allNumeric {
				continue
			}
			// Longer even lists are value/weight pairs.
			if len(parts) > 2 && len(parts)%2 != 0 {
				errors = append(errors, "SYNTAX: template range selector -> expected {min max} or value/weight pairs")
				continue
			}
			if len(parts) == 2 && (isTemplateSpace(value[start+1]) || isTemplateSpace(value[i-1])) {
				errors = append(errors, "SYNTAX: template range selector -> unexpected space inside {min max}")
			}
		}
	}
	return errors
}

func validateTemplateRSelectors(value string) []string {
	var errors []string
	for _, token := range templateIdentifiers(value) {
		if !isRSelectorCandidate(token) {
			continue
		}
		if !isAllDigits(token[1:]) {
			errors = append(errors, fmt.Sprintf("SYNTAX: template R selector -> '%s'", token))
		}
	}
	return errors
}

func isRSelectorCandidate(token string) bool {
	if len(token) < 2 {
		return false
	}
	first := token[0]
	if first != 'R' && first != 'r' {
		return false
	}
	return token[1] >= '0' && token[1] <= '9'
}

func isTemplateSpace(b byte) bool {
	return b == ' ' || b == '\t'
}

func isAllDigits(value string) bool {
	if value == "" {
		return false
	}
	for i := 0; i < len(value); i++ {
		if value[i] < '0' || value[i] > '9' {
			return false
		}
	}
	return true
}

func templateIdentifiers(value string) []string {
	var result []string
	for pos := 0; pos < len(value); {
		start, end := nextWord(value, pos)
		if start < end && (value[start] < '0' || value[start] > '9') {
			result = append(result, value[start:end])
		}
		pos = end
	}
	return result
}

func isTemplateSelectorToken(token string) bool {
	upper := strings.ToUpper(token)
	if upper == "ITEM" || upper == "CONTAINER" {
		return true
	}
	if len(upper) > 1 && upper[0] == 'R' {
		for i := 1; i < len(upper); i++ {
			if upper[i] < '0' || upper[i] > '9' {
				return false
			}
		}
		return true
	}
	return false
}

// precededByDataMember reports whether the identifier starting at start is a
// member access on a data-storage accessor (TAG0.foo, VAR.a.foo, LOCAL.foo, ...).
// Such members are arbitrary names, not references to definitions.
func precededByDataMember(line string, start int) bool {
	for start > 0 && line[start-1] == '.' {
		end := start - 1
		start = end
		for start > 0 && isWordByte(line[start-1]) {
			start--
		}
		if dataMemberPrefixes[strings.ToUpper(line[start:end])] {
			return true
		}
	}
	return false
}

// isWordByte accepts non-ASCII bytes because Sphere allows them in names.
func isWordByte(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') || b == '_' || b >= 0x80
}

type referenceKey struct {
	file string
	line int
	id   string
}

func findUndefinedReferences(references []referenceUse, defIndex map[string]definitionLocation, defnameIndex map[string]definitionLocation, idIndex map[string]definitionLocation) []lintIssue {
	if len(references) == 0 {
		return nil
	}
	var errors []lintIssue
	seen := make(map[referenceKey]bool)
	for _, ref := range references {
		if _, ok := defnameIndex[ref.id]; ok {
			continue
		}
		if _, ok := idIndex[ref.id]; ok {
			continue
		}
		found := false
		for _, defType := range ref.defTypes {
			key := defType + " " + ref.id
			if _, ok := defIndex[key]; ok {
				found = true
				break
			}
		}
		if found {
			continue
		}
		typeLabel := strings.Join(ref.defTypes, "/")
		errKey := referenceKey{file: ref.file, line: ref.line, id: ref.id}
		if seen[errKey] {
			continue
		}
		seen[errKey] = true
		errors = append(errors, lintIssue{
			file: ref.file,
			line: ref.line,
			kind: "UNDECLARED",
			msg:  fmt.Sprintf("UNDECLARED: '%s' not defined as %s", ref.id, typeLabel),
		})
	}
	return errors
}

func firstField(value string) string {
	if value == "" {
		return ""
	}
	fields := strings.Fields(value)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

func recordDefName(defnameIndex map[string]definitionLocation, name, file string, lineNum int) {
	upper := strings.ToUpper(name)
	if upper == "" {
		return
	}
	if _, ok := defnameIndex[upper]; ok {
		return
	}
	defnameIndex[upper] = definitionLocation{file: file, line: lineNum}
}

func recordIdentifier(idIndex map[string]definitionLocation, name, file string, lineNum int) {
	upper := strings.ToUpper(name)
	if upper == "" {
		return
	}
	if _, ok := idIndex[upper]; ok {
		return
	}
	idIndex[upper] = definitionLocation{file: file, line: lineNum}
}

func isAliasSection(section string) bool {
	return section == "RESDEFNAME" || section == "RES_RESDEFNAME"
}

func isDefnameSection(section string) bool {
	return section == "DEFNAME" || section == "TYPEDEFS" || isAliasSection(section)
}

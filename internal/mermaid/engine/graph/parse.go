package graph

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"charm.land/glow/v3/internal/mermaid/engine/diagram"
)

const (
	defaultBoxBorderPadding  = 1
	defaultPaddingX          = 5
	defaultPaddingY          = 5
	dirLR                    = "LR"
	dirTD                    = "TD"
	maxGraphLogicalLines     = 512
	maxGraphLogicalLineBytes = 4096
	maxGraphNodes            = 512
	maxGraphEdges            = 2048
	maxParallelEdgesPerPair  = 16
	maxParseDepth            = 64
)

var (
	subgraphHeaderPattern = regexp.MustCompile(`^(\S+)\s*\[(.+)\]$`)
	paddingPattern        = regexp.MustCompile(`^(?i)padding([xy])\s*=\s*(\d+)$`)
	subgraphPattern       = regexp.MustCompile(`^\s*subgraph\s+(.+)$`)
	endPattern            = regexp.MustCompile(`^\s*end\s*$`)
	classDefPattern       = regexp.MustCompile(`^classDef(?:\s|$)`)
	bidirLabelPattern     = regexp.MustCompile(`(?s)^(.+)\s*<-->\s*\|(.+)\|\s*(.+)$`)
	bidirPattern          = regexp.MustCompile(`(?s)^(.+)\s*<-->\s*(.+)$`)
	edgeLabelPattern      = regexp.MustCompile(`(?s)^(.+)\s*` + edgeArrowPattern + `\s*\|(.+)\|\s*(.+)$`)
	edgePlainPattern      = regexp.MustCompile(`(?s)^(.+)\s*` + edgeArrowPattern + `\s*(.+)$`)
	classDefAssignPattern = regexp.MustCompile(`^classDef\s+(.+)\s+(.+)$`)
)

// Properties holds a parsed flowchart/graph model and its layout settings.
type Properties struct {
	ShowCoords       bool
	data             *orderedMap[string, []textEdge]
	nodeSpecs        map[string]graphNodeSpec
	styleClasses     *map[string]styleClass
	boxBorderPadding int
	graphDirection   string
	styleType        string
	paddingX         int
	paddingY         int
	subgraphs        []*textSubgraph
	useASCII         bool
	edgeCount        int
	pairEdgeCounts   map[stringPair]int
}

type stringPair struct {
	a, b string
}

func makeStringPair(x, y string) stringPair {
	if x <= y {
		return stringPair{a: x, b: y}
	}
	return stringPair{a: y, b: x}
}

type textNode struct {
	name       string
	label      graphLabel
	hasLabel   bool
	styleClass string
}

type graphNodeSpec struct {
	label           graphLabel
	labelIsExplicit bool
	styleClass      string
}

type textEdge struct {
	parent          textNode
	child           textNode
	label           string
	isBidirectional bool
	stroke          edgeStroke
	head            edgeHead
}

type textSubgraph struct {
	id       string
	name     string
	label    graphLabel
	nodes    []string
	parent   *textSubgraph
	children []*textSubgraph
}

func parseSubgraphHeader(header string) textSubgraph {
	trimmed := strings.TrimSpace(header)
	labelText := trimmed
	id := ""

	if match := subgraphHeaderPattern.FindStringSubmatch(trimmed); match != nil {
		id = strings.TrimSpace(match[1])
		labelText = strings.TrimSpace(match[2])
		labelText = strings.Trim(labelText, `"`)
	}

	return textSubgraph{
		id:    id,
		name:  labelText,
		label: newGraphLabel(labelText),
		nodes: []string{},
	}
}

func isEscaped(text string, index int) bool {
	backslashes := 0
	for i := index - 1; i >= 0 && text[i] == '\\'; i-- {
		backslashes++
	}
	return backslashes%2 == 1
}

func stripUnquotedComment(line string) string {
	if !strings.Contains(line, "%%") {
		return strings.TrimSpace(line)
	}
	inQuotes := false
	for i := 0; i < len(line); i++ {
		if line[i] == '"' && !isEscaped(line, i) {
			inQuotes = !inQuotes
			continue
		}
		if !inQuotes && strings.HasPrefix(line[i:], "%%") {
			return strings.TrimSpace(line[:i])
		}
	}
	return strings.TrimSpace(line)
}

func lastUnquotedSubstring(text, substring string) int {
	last := -1
	inQuotes := false
	for i := 0; i < len(text); i++ {
		if text[i] == '"' && !isEscaped(text, i) {
			inQuotes = !inQuotes
			continue
		}
		if !inQuotes && strings.HasPrefix(text[i:], substring) {
			last = i
			i += len(substring) - 1
		}
	}
	return last
}

func splitGraphLines(mermaid string) ([]string, error) {
	lines := []string{}
	var current strings.Builder
	bracketDepth := 0
	inQuotes := false

	for i := 0; i < len(mermaid); i++ {
		switch mermaid[i] {
		case '"':
			if !isEscaped(mermaid, i) {
				inQuotes = !inQuotes
			}
		case '[':
			if !inQuotes {
				bracketDepth++
			}
		case ']':
			if !inQuotes && bracketDepth > 0 {
				bracketDepth--
			}
		case '\n':
			if bracketDepth == 0 {
				if len(lines) >= maxGraphLogicalLines {
					return nil, diagram.ErrQuotaExceeded
				}
				lines = append(lines, current.String())
				current.Reset()
				continue
			}
		case '\\':
			if i+1 < len(mermaid) && mermaid[i+1] == 'n' && bracketDepth == 0 {
				if len(lines) >= maxGraphLogicalLines {
					return nil, diagram.ErrQuotaExceeded
				}
				lines = append(lines, current.String())
				current.Reset()
				i++
				continue
			}
		}

		current.WriteByte(mermaid[i])
		if current.Len() > maxGraphLogicalLineBytes {
			return nil, diagram.ErrQuotaExceeded
		}
	}

	if len(lines) >= maxGraphLogicalLines {
		return nil, diagram.ErrQuotaExceeded
	}
	return append(lines, current.String()), nil
}

func trimIntentionalOuterQuotes(labelText string) string {
	if len(labelText) >= 2 && labelText[0] == '"' && labelText[len(labelText)-1] == '"' {
		return labelText[1 : len(labelText)-1]
	}
	return labelText
}

func containsUnquotedClosingDelimiter(labelText, closeChars string) bool {
	inQuotes := false
	for i := 0; i < len(labelText); i++ {
		if labelText[i] == '"' {
			inQuotes = !inQuotes
			continue
		}
		if !strings.ContainsRune(closeChars, rune(labelText[i])) {
			continue
		}
		if !inQuotes {
			return true
		}
		if !strings.ContainsRune(labelText[i+1:], '"') {
			return true
		}
	}
	return false
}

func parseNode(line string) textNode {
	trimmedLine := strings.TrimSpace(line)
	styleClass := ""
	if idx := lastUnquotedSubstring(trimmedLine, ":::"); idx != -1 {
		styleClass = strings.TrimSpace(trimmedLine[idx+3:])
		trimmedLine = strings.TrimSpace(trimmedLine[:idx])
	}

	name := trimmedLine
	labelText := trimmedLine
	if !strings.ContainsAny(trimmedLine, "[({>") {
		return textNode{name: name, label: newGraphLabel(labelText), styleClass: styleClass}
	}
	for _, shape := range []struct {
		open  string
		close string
	}{
		{open: "[(", close: ")]"},
		{open: "{{", close: "}}"},
		{open: "{", close: "}"},
		{open: "[", close: "]"},
		{open: "([", close: "])"},
		{open: "((", close: "))"},
		{open: "(", close: ")"},
		{open: ">", close: "]"},
	} {
		if open := strings.Index(trimmedLine, shape.open); open > 0 && strings.HasSuffix(trimmedLine, shape.close) {
			candidateLabel := strings.TrimSpace(trimmedLine[open+len(shape.open) : len(trimmedLine)-len(shape.close)])
			if containsUnquotedClosingDelimiter(candidateLabel, shape.close) {
				continue
			}
			name = strings.TrimSpace(trimmedLine[:open])
			labelText = trimIntentionalOuterQuotes(candidateLabel)
			return textNode{name: name, label: newGraphLabel(labelText), hasLabel: true, styleClass: styleClass}
		}
	}

	return textNode{name: name, label: newGraphLabel(labelText), styleClass: styleClass}
}

func parseStyleClass(matchedLine []string) (styleClass, error) {
	if len(matchedLine) < 2 {
		return styleClass{}, errors.New("classDef requires a class name and styles")
	}
	className := strings.TrimSpace(matchedLine[0])
	styles := strings.TrimSpace(matchedLine[1])
	if className == "" || styles == "" {
		return styleClass{}, errors.New("classDef requires a class name and styles")
	}

	styleMap := make(map[string]string)
	for _, style := range strings.Split(styles, ",") {
		kv := strings.SplitN(strings.TrimSpace(style), ":", 2)
		if len(kv) != 2 || strings.TrimSpace(kv[0]) == "" || strings.TrimSpace(kv[1]) == "" {
			return styleClass{}, fmt.Errorf("invalid classDef style %q", style)
		}
		styleMap[strings.TrimSpace(kv[0])] = strings.TrimSpace(kv[1])
	}
	return styleClass{className, styleMap}, nil
}

func setArrowWithStyle(lhs, rhs []textNode, label string, isBidirectional bool, stroke edgeStroke, head edgeHead, gp *Properties) ([]textNode, error) {
	if len(lhs) > 0 && len(rhs) > 0 {
		remainingEdges := maxGraphEdges - gp.edgeCount
		if remainingEdges < 0 || len(rhs) > maxGraphEdges || len(lhs) > remainingEdges/len(rhs) {
			return nil, diagram.ErrQuotaExceeded
		}
	}
	if gp.pairEdgeCounts == nil {
		gp.pairEdgeCounts = make(map[stringPair]int)
	}
	for _, l := range lhs {
		for _, r := range rhs {
			pair := makeStringPair(l.name, r.name)
			if gp.pairEdgeCounts[pair] >= maxParallelEdgesPerPair {
				return nil, diagram.ErrQuotaExceeded
			}
			if err := setData(l, textEdge{l, r, label, isBidirectional, stroke, head}, gp.data, gp.nodeSpecs); err != nil {
				return nil, err
			}
			gp.pairEdgeCounts[pair]++
			gp.edgeCount++
		}
	}
	return rhs, nil
}

func setArrowWithLabel(lhs, rhs []textNode, label string, isBidirectional bool, gp *Properties) ([]textNode, error) {
	return setArrowWithStyle(lhs, rhs, label, isBidirectional, strokeSolid, headArrow, gp)
}

func setBidirectionalArrow(lhs, rhs []textNode, gp *Properties) ([]textNode, error) {
	return setArrowWithLabel(lhs, rhs, "", true, gp)
}

func rememberNode(node textNode, nodeSpecs map[string]graphNodeSpec) error {
	spec, exists := nodeSpecs[node.name]
	if !exists && len(nodeSpecs) >= maxGraphNodes {
		return diagram.ErrQuotaExceeded
	}
	if node.hasLabel || len(spec.label.lines) == 0 {
		spec.label = node.label
		spec.labelIsExplicit = node.hasLabel
	}
	if node.styleClass != "" {
		spec.styleClass = node.styleClass
	}
	nodeSpecs[node.name] = spec
	return nil
}

func addNode(node textNode, data *orderedMap[string, []textEdge], nodeSpecs map[string]graphNodeSpec) error {
	if err := rememberNode(node, nodeSpecs); err != nil {
		return err
	}
	if _, ok := data.get(node.name); !ok {
		data.set(node.name, []textEdge{})
	}
	return nil
}

func setData(parent textNode, edge textEdge, data *orderedMap[string, []textEdge], nodeSpecs map[string]graphNodeSpec) error {
	if err := rememberNode(parent, nodeSpecs); err != nil {
		return err
	}
	if err := rememberNode(edge.child, nodeSpecs); err != nil {
		return err
	}
	if children, ok := data.get(parent.name); ok {
		data.set(parent.name, append(children, edge))
	} else {
		data.set(parent.name, []textEdge{edge})
	}
	if _, ok := data.get(edge.child.name); !ok {
		data.set(edge.child.name, []textEdge{})
	}
	return nil
}

const edgeArrowPattern = `(-->|-\.->|==>|---|--o|--x)`

func classifyArrowToken(token string) (edgeStroke, edgeHead) {
	switch token {
	case "-.->":
		return strokeDotted, headArrow
	case "==>":
		return strokeThick, headArrow
	case "---":
		return strokeSolid, headNone
	case "--o":
		return strokeSolid, headCircle
	case "--x":
		return strokeSolid, headCross
	default:
		return strokeSolid, headArrow
	}
}

func splitUnquotedAmpersand(line string) []string {
	bracketDepth := 0
	parenDepth := 0
	braceDepth := 0
	asymDepth := 0
	inQuotes := false
	var parts []string
	segStart := 0

	for i := 0; i < len(line); i++ {
		ch := line[i]
		if ch == '"' && !isEscaped(line, i) {
			inQuotes = !inQuotes
			continue
		}
		if inQuotes {
			continue
		}

		switch ch {
		case '[':
			bracketDepth++
		case ']':
			if bracketDepth > 0 {
				bracketDepth--
			} else if asymDepth > 0 {
				asymDepth--
			}
		case '(':
			parenDepth++
		case ')':
			if parenDepth > 0 {
				parenDepth--
			}
		case '{':
			braceDepth++
		case '}':
			if braceDepth > 0 {
				braceDepth--
			}
		case '>':
			if bracketDepth == 0 && parenDepth == 0 && braceDepth == 0 && asymDepth == 0 &&
				i > 0 && line[i-1] != ' ' && line[i-1] != '\t' && line[i-1] != '-' && line[i-1] != '=' && line[i-1] != '<' {
				asymDepth++
			}
		case '&':
			if bracketDepth == 0 && parenDepth == 0 && braceDepth == 0 && asymDepth == 0 {
				if i > 0 && (line[i-1] == ' ' || line[i-1] == '\t') &&
					i+1 < len(line) && (line[i+1] == ' ' || line[i+1] == '\t') {
					part := strings.TrimSpace(line[segStart:i])
					if part == "" {
						return nil
					}
					parts = append(parts, part)
					segStart = i + 1
				}
			}
		}
	}

	if len(parts) == 0 {
		return nil
	}
	tail := strings.TrimSpace(line[segStart:])
	if tail == "" {
		return nil
	}
	return append(parts, tail)
}

func hasAnyArrowToken(line string) bool {
	return strings.Contains(line, "--") || strings.Contains(line, "==>") || strings.Contains(line, "-.->")
}

var errUnparsedLine = errors.New("could not parse line")

func (gp *Properties) parseEdgeSides(lhsRaw, rhsRaw string, depth int) ([]textNode, []textNode, error) {
	lhs, err := gp.parseStringDepth(lhsRaw, depth+1)
	if err != nil {
		if errors.Is(err, diagram.ErrQuotaExceeded) {
			return nil, nil, err
		}
		lhs = []textNode{parseNode(lhsRaw)}
	}
	rhs, err := gp.parseStringDepth(rhsRaw, depth+1)
	if err != nil {
		if errors.Is(err, diagram.ErrQuotaExceeded) {
			return nil, nil, err
		}
		rhs = []textNode{parseNode(rhsRaw)}
	}
	return lhs, rhs, nil
}

func (gp *Properties) parseBidirEdge(line string, depth int) ([]textNode, bool, error) {
	if match := bidirLabelPattern.FindStringSubmatch(line); match != nil {
		lhs, rhs, err := gp.parseEdgeSides(match[1], match[3], depth)
		if err != nil {
			return nil, true, err
		}
		nodes, err := setArrowWithLabel(lhs, rhs, match[2], true, gp)
		return nodes, true, err
	}
	if match := bidirPattern.FindStringSubmatch(line); match != nil {
		lhs, rhs, err := gp.parseEdgeSides(match[1], match[2], depth)
		if err != nil {
			return nil, true, err
		}
		nodes, err := setBidirectionalArrow(lhs, rhs, gp)
		return nodes, true, err
	}
	return nil, false, nil
}

func (gp *Properties) parseArrowEdge(line string, depth int) ([]textNode, bool, error) {
	if strings.ContainsRune(line, '|') {
		if match := edgeLabelPattern.FindStringSubmatch(line); match != nil {
			lhs, rhs, err := gp.parseEdgeSides(match[1], match[4], depth)
			if err != nil {
				return nil, true, err
			}
			stroke, head := classifyArrowToken(match[2])
			nodes, err := setArrowWithStyle(lhs, rhs, match[3], false, stroke, head, gp)
			return nodes, true, err
		}
	}
	if match := edgePlainPattern.FindStringSubmatch(line); match != nil {
		lhs, rhs, err := gp.parseEdgeSides(match[1], match[3], depth)
		if err != nil {
			return nil, true, err
		}
		stroke, head := classifyArrowToken(match[2])
		nodes, err := setArrowWithStyle(lhs, rhs, "", false, stroke, head, gp)
		return nodes, true, err
	}
	return nil, false, nil
}

func (gp *Properties) parseAmpersandList(line string, depth int) ([]textNode, bool, error) {
	parts := splitUnquotedAmpersand(line)
	if len(parts) == 0 {
		return nil, false, nil
	}
	out := make([]textNode, 0, len(parts))
	for _, part := range parts {
		sub, err := gp.parseStringDepth(part, depth+1)
		if err == nil {
			out = append(out, sub...)
			continue
		}
		if errors.Is(err, diagram.ErrQuotaExceeded) {
			return nil, true, err
		}
		out = append(out, parseNode(part))
	}
	return out, true, nil
}

func (gp *Properties) parseString(line string) ([]textNode, error) {
	return gp.parseStringDepth(line, 0)
}

func (gp *Properties) parseStringDepth(line string, depth int) ([]textNode, error) {
	if depth > maxParseDepth {
		return nil, diagram.ErrQuotaExceeded
	}
	if strings.TrimSpace(line) == "" {
		return []textNode{}, nil
	}
	hasBidir := strings.Contains(line, "<-->")
	hasArrow := hasBidir || hasAnyArrowToken(line)
	hasClassDef := strings.Contains(line, "classDef")
	hasAmp := strings.Contains(line, "&")
	if !hasBidir && !hasArrow && !hasClassDef && !hasAmp {
		return nil, errUnparsedLine
	}

	if hasBidir {
		if nodes, ok, err := gp.parseBidirEdge(line, depth); ok {
			return nodes, err
		}
	}
	if hasArrow {
		if nodes, ok, err := gp.parseArrowEdge(line, depth); ok {
			return nodes, err
		}
	}
	if hasClassDef {
		if match := classDefAssignPattern.FindStringSubmatch(line); match != nil {
			s, err := parseStyleClass(match[1:])
			if err != nil {
				return nil, err
			}
			(*gp.styleClasses)[s.name] = s
			return []textNode{}, nil
		}
	}
	if hasAmp {
		if nodes, ok, err := gp.parseAmpersandList(line, depth); ok {
			return nodes, err
		}
	}
	return []textNode{}, errUnparsedLine
}

func (gp *Properties) parseBodyLine(line, trimmedLine string) error {
	nodes, err := gp.parseString(line)
	if err == nil {
		for _, node := range nodes {
			if err := addNode(node, gp.data, gp.nodeSpecs); err != nil {
				return err
			}
		}
		return nil
	}
	if errors.Is(err, diagram.ErrQuotaExceeded) || classDefPattern.MatchString(trimmedLine) {
		return err
	}
	return addNode(parseNode(line), gp.data, gp.nodeSpecs)
}

// Parse parses a flowchart or graph diagram into Properties.
func Parse(mermaid, styleType string) (*Properties, error) {
	rawLines, err := splitGraphLines(mermaid)
	if err != nil {
		return nil, err
	}

	lines := make([]string, 0, len(rawLines))
	for _, line := range rawLines {
		if line == "---" {
			break
		}
		if strings.HasPrefix(strings.TrimSpace(line), "%%") {
			continue
		}
		line = stripUnquotedComment(line)
		if len(strings.TrimSpace(line)) > 0 {
			lines = append(lines, line)
		}
	}

	data := newOrderedMap[string, []textEdge]()
	styleClasses := make(map[string]styleClass)
	properties := Properties{
		data:             data,
		nodeSpecs:        make(map[string]graphNodeSpec),
		styleClasses:     &styleClasses,
		boxBorderPadding: defaultBoxBorderPadding,
		graphDirection:   "",
		styleType:        styleType,
		paddingX:         defaultPaddingX,
		paddingY:         defaultPaddingY,
		subgraphs:        []*textSubgraph{},
	}

	for len(lines) > 0 {
		trimmed := strings.TrimSpace(lines[0])
		if trimmed == "" {
			lines = lines[1:]
			continue
		}
		if match := paddingPattern.FindStringSubmatch(trimmed); match != nil {
			paddingValue, err := strconv.Atoi(match[2])
			if err != nil {
				return &properties, fmt.Errorf("invalid padding value: %w", err)
			}
			if strings.EqualFold(match[1], "x") {
				properties.paddingX = paddingValue
			} else {
				properties.paddingY = paddingValue
			}
			lines = lines[1:]
			continue
		}
		break
	}

	if len(lines) == 0 {
		return &properties, errors.New("missing graph definition")
	}

	fields := strings.Fields(strings.TrimRight(lines[0], "; \t\r"))
	if len(fields) == 0 || (fields[0] != "graph" && fields[0] != "flowchart") {
		return &properties, fmt.Errorf("unsupported graph type %q", strings.TrimSpace(lines[0]))
	}
	if len(fields) > 2 {
		return &properties, fmt.Errorf("unexpected tokens after graph direction: %q", strings.Join(fields[2:], " "))
	}

	properties.graphDirection = dirTD
	if len(fields) == 2 {
		switch fields[1] {
		case dirLR, "RL":
			properties.graphDirection = dirLR
		case dirTD, "TB", "BT":
			properties.graphDirection = dirTD
		default:
			return &properties, fmt.Errorf("unsupported graph direction %q", fields[1])
		}
	}
	lines = lines[1:]

	subgraphStack := []*textSubgraph{}
	for _, line := range lines {
		trimmedLine := strings.TrimSpace(line)

		if match := subgraphPattern.FindStringSubmatch(trimmedLine); match != nil {
			header := parseSubgraphHeader(match[1])
			newSubgraph := &textSubgraph{
				id:       header.id,
				name:     header.name,
				label:    header.label,
				nodes:    []string{},
				children: []*textSubgraph{},
			}
			if len(subgraphStack) > 0 {
				parent := subgraphStack[len(subgraphStack)-1]
				newSubgraph.parent = parent
				parent.children = append(parent.children, newSubgraph)
			}
			subgraphStack = append(subgraphStack, newSubgraph)
			properties.subgraphs = append(properties.subgraphs, newSubgraph)
			continue
		}

		if endPattern.MatchString(trimmedLine) {
			if len(subgraphStack) > 0 {
				subgraphStack = subgraphStack[:len(subgraphStack)-1]
			}
			continue
		}

		prevEntries := len(data.entries())

		if err := properties.parseBodyLine(line, trimmedLine); err != nil {
			return &properties, err
		}

		if len(subgraphStack) > 0 {
			for _, entry := range data.entries()[prevEntries:] {
				nodeName := entry.key
				for _, sg := range subgraphStack {
					if !containsNodeName(sg.nodes, nodeName) {
						sg.nodes = append(sg.nodes, nodeName)
					}
				}
			}
		}
	}
	return &properties, nil
}

func containsNodeName(nodes []string, name string) bool {
	for _, n := range nodes {
		if n == name {
			return true
		}
	}
	return false
}

// Apply overrides layout settings on Properties from config.
func (gp *Properties) Apply(config *diagram.Config) {
	if config == nil {
		return
	}
	gp.boxBorderPadding = config.BoxBorderPadding
	gp.paddingX = config.PaddingBetweenX
	gp.paddingY = config.PaddingBetweenY
	if config.StyleType != "" {
		gp.styleType = config.StyleType
	}
	gp.useASCII = config.UseASCII
	gp.ShowCoords = config.ShowCoords
}

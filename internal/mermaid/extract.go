package mermaid

import (
	"sort"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/text"
)

type blockSpan struct {
	Index              int
	StartLine          int
	EndLine            int
	OpenPrefix         string
	ContinuationPrefix string
	BlockquoteDepth    int
	Source             string
}

func splitLinesPreservingEOF(md string) ([]string, bool) {
	hasTrailingNewline := strings.HasSuffix(md, "\n")
	trimmed := strings.TrimSuffix(md, "\n")
	if trimmed == "" {
		if hasTrailingNewline {
			return []string{""}, true
		}
		return nil, false
	}
	return strings.Split(trimmed, "\n"), hasTrailingNewline
}

func buildLineStarts(lines []string) []int {
	starts := make([]int, len(lines))
	offset := 0
	for i, line := range lines {
		starts[i] = offset
		offset += len(line) + 1
	}
	return starts
}

func lineIndexForOffset(lineStarts []int, offset int) int {
	if len(lineStarts) == 0 {
		return 0
	}
	idx := sort.Search(len(lineStarts), func(i int) bool {
		return lineStarts[i] > offset
	}) - 1
	if idx < 0 {
		return 0
	}
	return idx
}

func extractMermaidBlocks(md string) []blockSpan {
	if md == "" {
		return nil
	}
	lines, _ := splitLinesPreservingEOF(md)
	if len(lines) == 0 {
		return nil
	}
	lineStarts := buildLineStarts(lines)

	src := []byte(md)
	parser := goldmark.New(goldmark.WithExtensions(extension.GFM, extension.DefinitionList))
	doc := parser.Parser().Parse(text.NewReader(src))

	var blocks []blockSpan
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		fcb, ok := n.(*ast.FencedCodeBlock)
		if !ok || fcb.Info == nil {
			return ast.WalkContinue, nil
		}
		infoText := string(fcb.Info.Segment.Value(src))
		fields := strings.Fields(infoText)
		if len(fields) == 0 || !strings.EqualFold(fields[0], "mermaid") {
			return ast.WalkContinue, nil
		}

		startLine := lineIndexForOffset(lineStarts, fcb.Info.Segment.Start)
		if startLine < 0 || startLine >= len(lines) {
			return ast.WalkContinue, nil
		}
		infoRelOffset := fcb.Info.Segment.Start - lineStarts[startLine]
		openPrefix, fenceRune, openFenceLen, ok := parseOpeningFenceLine(lines[startLine], infoRelOffset)
		if !ok {
			return ast.WalkContinue, nil
		}

		inListItem := hasListItemAncestor(fcb)
		bqDepth, listIndent, contPrefix, ok := parseOpenContainerPrefix(openPrefix, inListItem)
		if !ok {
			return ast.WalkContinue, nil
		}

		scanStart := startLine + 1
		if fcb.Lines().Len() > 0 {
			lastSeg := fcb.Lines().At(fcb.Lines().Len() - 1)
			ref := lastSeg.Stop - 1
			if lastSeg.Stop <= lastSeg.Start {
				ref = lastSeg.Start
			}
			scanStart = lineIndexForOffset(lineStarts, ref) + 1
		}

		endLine, valid := resolveClosingLine(lines, scanStart, bqDepth, inListItem, listIndent, fenceRune, openFenceLen)
		if !valid || endLine < startLine {
			return ast.WalkContinue, nil
		}

		var body strings.Builder
		for i := 0; i < fcb.Lines().Len(); i++ {
			seg := fcb.Lines().At(i)
			body.Write(seg.Value(src))
		}

		blocks = append(blocks, blockSpan{
			Index:              len(blocks),
			StartLine:          startLine,
			EndLine:            endLine,
			OpenPrefix:         openPrefix,
			ContinuationPrefix: contPrefix,
			BlockquoteDepth:    bqDepth,
			Source:             body.String(),
		})
		return ast.WalkContinue, nil
	})

	return blocks
}

func hasListItemAncestor(n ast.Node) bool {
	for p := n.Parent(); p != nil; p = p.Parent() {
		if _, ok := p.(*ast.ListItem); ok {
			return true
		}
	}
	return false
}

func parseOpeningFenceLine(line string, infoOffset int) (openPrefix string, fenceRune byte, fenceLen int, ok bool) {
	if infoOffset < 0 || infoOffset > len(line) {
		return "", 0, 0, false
	}
	// Walk backward from infoOffset across the fence characters (` or ~).
	endFence := infoOffset
	for endFence > 0 && (line[endFence-1] == ' ' || line[endFence-1] == '\t') {
		endFence--
	}
	if endFence == 0 {
		return "", 0, 0, false
	}
	r := line[endFence-1]
	if r != '`' && r != '~' {
		return "", 0, 0, false
	}
	startFence := endFence
	for startFence > 0 && line[startFence-1] == r {
		startFence--
	}
	fenceLen = endFence - startFence
	if fenceLen < 3 {
		return "", 0, 0, false
	}
	return line[:startFence], r, fenceLen, true
}

func expandTabsFromCol(s string, startCol int) string {
	var sb strings.Builder
	col := startCol
	for i := 0; i < len(s); i++ {
		if s[i] == '\t' {
			spaces := 4 - (col % 4)
			for j := 0; j < spaces; j++ {
				sb.WriteByte(' ')
			}
			col += spaces
			continue
		}
		sb.WriteByte(s[i])
		col++
	}
	return sb.String()
}

// consumeBlockquotes strips zero or more CommonMark blockquote markers
// (`0-3` expanded leading spaces, `>`, optional single trailing space/tab slot)
// in O(len(s)) time and memory.
func consumeBlockquotes(s string) (depth int, consumedPrefix string, rest string, col int) {
	pos := 0
	c := 0
	pendingSpaces := 0
	var prefix strings.Builder

	for {
		j := pos
		tempCol := c + pendingSpaces
		spaces := pendingSpaces
		for j < len(s) && (s[j] == ' ' || s[j] == '\t') {
			if s[j] == '\t' {
				step := 4 - (tempCol % 4)
				spaces += step
				tempCol += step
			} else {
				spaces++
				tempCol++
			}
			if spaces > 3 {
				break
			}
			j++
		}
		if spaces <= 3 && j < len(s) && s[j] == '>' {
			depth++
			for k := 0; k < pendingSpaces; k++ {
				prefix.WriteByte(' ')
			}
			pendingSpaces = 0
			prefix.WriteString(s[pos : j+1])
			j++
			tempCol++
			if j < len(s) && s[j] == ' ' {
				prefix.WriteByte(' ')
				j++
				tempCol++
			} else if j < len(s) && s[j] == '\t' {
				tabSpaces := 4 - (tempCol % 4)
				prefix.WriteByte(' ')
				pendingSpaces = tabSpaces - 1
				pos = j + 1
				c = tempCol + 1
				continue
			}
			pos = j
			c = tempCol
			continue
		}
		break
	}

	if pendingSpaces > 0 {
		rest = strings.Repeat(" ", pendingSpaces) + s[pos:]
	} else {
		rest = s[pos:]
	}
	return depth, prefix.String(), rest, c
}

func parseOpenContainerPrefix(openPrefix string, inListItem bool) (bqDepth int, listIndent int, contPrefix string, ok bool) {
	depth, bqConsumed, rest, startCol := consumeBlockquotes(openPrefix)
	bqExpanded := expandTabsFromCol(bqConsumed, 0)

	if !inListItem {
		// Outside list items, only 0-3 fence-local spaces (with no '>' or tabs >= 4) are valid.
		expandedRest := expandTabsFromCol(rest, startCol)
		if len(expandedRest) > 3 || strings.Trim(expandedRest, " ") != "" {
			return 0, 0, "", false
		}
		return depth, 0, bqExpanded + expandedRest, true
	}

	// Inside a list item, any '>' after the leading blockquote chain is an
	// unsupported mixed container (e.g., "- > ```mermaid").
	if strings.ContainsRune(rest, '>') {
		return 0, 0, "", false
	}

	expandedRest := expandTabsFromCol(rest, startCol)
	trimmedLeft := strings.TrimLeft(expandedRest, " ")
	leadingSpaces := len(expandedRest) - len(trimmedLeft)

	if trimmedLeft == "" {
		// List-continuation line inside *ast.ListItem.
		if leadingSpaces == 0 {
			return 0, 0, "", false
		}
		listIndent = max(1, leadingSpaces-3)
		return depth, listIndent, bqExpanded + expandedRest, true
	}

	// Must be a single list marker (`-`, `*`, `+`, or digits+`.`/`)`) + whitespace.
	markerLen := parseListMarkerLen(trimmedLeft)
	if markerLen == 0 {
		return 0, 0, "", false
	}
	afterMarker := trimmedLeft[markerLen:]
	if strings.Trim(afterMarker, " ") != "" {
		return 0, 0, "", false
	}
	wsLen := len(afterMarker)
	if wsLen == 0 {
		return 0, 0, "", false
	}
	// If there are > 4 spaces after the marker (tab-expanded or indented code),
	// fence-local indent is capped at 0-3 spaces while marker width is 1..4.
	contSpaces := leadingSpaces + markerLen + wsLen
	listIndent = leadingSpaces + markerLen + 1
	if wsLen <= 4 {
		listIndent = leadingSpaces + markerLen + min(wsLen, 4)
	}
	return depth, listIndent, bqExpanded + strings.Repeat(" ", contSpaces), true
}

func parseListMarkerLen(s string) int {
	if s == "" {
		return 0
	}
	if s[0] == '-' || s[0] == '*' || s[0] == '+' {
		if len(s) > 1 && s[1] == ' ' {
			return 1
		}
		return 0
	}
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
		if i > 9 {
			return 0
		}
	}
	if i == 0 || i >= len(s) {
		return 0
	}
	if (s[i] == '.' || s[i] == ')') && i+1 < len(s) && s[i+1] == ' ' {
		return i + 1
	}
	return 0
}

func resolveClosingLine(lines []string, scanStart, bqDepth int, inListItem bool, listIndent int, fenceRune byte, openFenceLen int) (int, bool) {
	if scanStart >= len(lines) {
		return len(lines) - 1, true
	}

	line := lines[scanStart]
	depth, _, rest, startCol := consumeBlockquotes(line)
	if depth < bqDepth {
		// Exited blockquote: check for orphan closing fence from unsupported container.
		if looksLikeOrphanClosingFence(line, fenceRune, openFenceLen) {
			return 0, false
		}
		return scanStart - 1, true
	}
	if depth > bqDepth {
		return 0, false
	}

	expandedRest := expandTabsFromCol(rest, startCol)
	if inListItem {
		leading := len(expandedRest) - len(strings.TrimLeft(expandedRest, " "))
		if leading < listIndent {
			if looksLikeOrphanClosingFence(line, fenceRune, openFenceLen) {
				return 0, false
			}
			return scanStart - 1, true
		}
		expandedRest = expandedRest[listIndent:]
	}

	if isValidClosingFence(expandedRest, fenceRune, openFenceLen) {
		return scanStart, true
	}
	return 0, false
}

func isValidClosingFence(s string, fenceRune byte, openFenceLen int) bool {
	spaces := 0
	i := 0
	for i < len(s) && s[i] == ' ' {
		spaces++
		i++
	}
	if spaces > 3 {
		return false
	}
	count := 0
	for i < len(s) && s[i] == fenceRune {
		count++
		i++
	}
	if count < openFenceLen {
		return false
	}
	return strings.Trim(s[i:], " \t") == ""
}

func looksLikeOrphanClosingFence(line string, fenceRune byte, openFenceLen int) bool {
	s := expandTabsFromCol(line, 0)
	for {
		trimmed := strings.TrimLeft(s, " >")
		if len(trimmed) < len(s) {
			s = trimmed
			continue
		}
		if markerLen := parseListMarkerLen(s); markerLen > 0 {
			s = strings.TrimLeft(s[markerLen:], " ")
			continue
		}
		break
	}
	return isValidClosingFence(s, fenceRune, openFenceLen)
}

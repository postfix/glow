package sequence

import (
	"fmt"
	"strings"

	"charm.land/glow/v3/internal/mermaid/engine/diagram"
	"github.com/mattn/go-runewidth"
)

const (
	defaultSelfMessageWidth   = 4
	defaultMessageSpacing     = 1
	defaultParticipantSpacing = 5
	boxPaddingLeftRight       = 2
	minBoxWidth               = 3
	boxBorderWidth            = 2
	labelLeftMargin           = 2
	labelBufferSpace          = 10
	frameIndent               = 2
	frameLabelInset           = 2
	maxSequenceWidth          = 16384
	maxSequenceOutputBytes    = 262144
)

func displayWidth(s string) int {
	width := 0
	for _, r := range s {
		if w := runeCellWidth(r); w > 0 {
			width += w
		}
	}
	return width
}

func isDrawingRune(r rune) bool {
	return r >= 0x2500 && r <= 0x257f || r == '►' || r == '◄' || r == '×'
}

func isStructuralRune(r rune) bool {
	return isDrawingRune(r) || strings.ContainsRune("+-|.<>#^v", r)
}

type textCell struct {
	content      string
	textual      bool
	continuation bool
}

var continuationCell = textCell{continuation: true}

func cellRune(r rune) textCell { return textCell{content: string(r)} }

func isRuneCell(cell textCell, r rune) bool {
	return !cell.textual && !cell.continuation && cell.content == string(r)
}

func textualCell(s string) textCell { return textCell{content: s, textual: true} }

func isTextualCell(cell textCell) bool { return cell.textual && !cell.continuation }

func appendCellText(cell textCell, s string) textCell {
	cell.content += s
	cell.textual = true
	return cell
}

func textCells(s string) []textCell {
	cells := make([]textCell, 0, displayWidth(s))
	pending := ""
	for _, r := range s {
		width := runeCellWidth(r)
		if width == 0 {
			i := len(cells) - 1
			for i >= 0 && cells[i].continuation {
				i--
			}
			if i >= 0 && isTextualCell(cells[i]) {
				cells[i] = appendCellText(cells[i], string(r))
			} else {
				pending += string(r)
			}
			continue
		}

		textual := r != ' ' && !isStructuralRune(r)
		content := string(r)
		if textual && pending != "" {
			content = pending + content
			pending = ""
		}
		if textual {
			cells = append(cells, textualCell(content))
		} else {
			cells = append(cells, cellRune(r))
		}
		for i := 1; i < width; i++ {
			cells = append(cells, continuationCell)
		}
	}
	if pending != "" {
		cells = append(cells, textualCell(pending))
	}
	return cells
}

func runeCellWidth(r rune) int {
	if isDrawingRune(r) {
		return 1
	}
	return runewidth.RuneWidth(r)
}

func putText(line []textCell, col int, text string) {
	putTextBefore(line, col, text, len(line))
}

func putTextBefore(line []textCell, col int, text string, end int) {
	pending := ""
	lastBase := -1
	for _, r := range text {
		width := runeCellWidth(r)
		if width == 0 {
			if lastBase >= 0 {
				line[lastBase] = appendCellText(line[lastBase], string(r))
			} else {
				pending += string(r)
			}
			continue
		}
		if col < 0 || col+width > end || col >= len(line) {
			return
		}
		line[col] = textualCell(pending + string(r))
		pending = ""
		lastBase = col
		for i := 1; i < width && col+i < len(line); i++ {
			line[col+i] = continuationCell
		}
		col += width
	}
	if pending != "" && col >= 0 && col < len(line) && col < end && isTextualCell(line[col]) {
		line[col] = appendCellText(line[col], pending)
	}
}

func trimCells(line []textCell) string {
	end := len(line)
	for end > 0 && !line[end-1].textual && !line[end-1].continuation && line[end-1].content == " " {
		end--
	}
	var sb strings.Builder
	for _, cell := range line[:end] {
		if !cell.continuation {
			sb.WriteString(cell.content)
		}
	}
	return sb.String()
}

type diagramLayout struct {
	participantWidths  []int
	participantCenters []int
	totalWidth         int
	messageSpacing     int
	selfMessageWidth   int
}

func calculateLayout(sd *Diagram, config *diagram.Config) *diagramLayout {
	participantSpacing := config.SequenceParticipantSpacing
	if participantSpacing <= 0 {
		participantSpacing = defaultParticipantSpacing
	}

	widths := make([]int, len(sd.Participants))
	for i, p := range sd.Participants {
		w := displayWidth(p.Label) + boxPaddingLeftRight
		if w < minBoxWidth {
			w = minBoxWidth
		}
		widths[i] = w
	}

	centers := make([]int, len(sd.Participants))
	currentX := 0
	for i := range sd.Participants {
		boxWidth := widths[i] + boxBorderWidth
		if i == 0 {
			centers[i] = boxWidth / 2
			currentX = boxWidth
		} else {
			currentX += participantSpacing
			centers[i] = currentX + boxWidth/2
			currentX += boxWidth
		}
	}

	last := len(sd.Participants) - 1
	totalWidth := centers[last] + (widths[last]+boxBorderWidth)/2

	msgSpacing := config.SequenceMessageSpacing
	if msgSpacing <= 0 {
		msgSpacing = defaultMessageSpacing
	}
	selfWidth := config.SequenceSelfMessageWidth
	if selfWidth <= 0 {
		selfWidth = defaultSelfMessageWidth
	}

	return &diagramLayout{
		participantWidths:  widths,
		participantCenters: centers,
		totalWidth:         totalWidth,
		messageSpacing:     msgSpacing,
		selfMessageWidth:   selfWidth,
	}
}

// Render renders a parsed Diagram into Unicode or ASCII text.
func Render(sd *Diagram, config *diagram.Config) (string, error) {
	if sd == nil || len(sd.Participants) == 0 {
		return "", fmt.Errorf("no participants")
	}
	if config == nil {
		config = diagram.DefaultConfig()
	}

	chars := Unicode
	if config.UseASCII {
		chars = ASCII
	}

	layout := calculateLayout(sd, config)
	if layout.totalWidth > maxSequenceWidth {
		return "", diagram.ErrQuotaExceeded
	}

	events := sd.Events
	if len(events) == 0 {
		events = make([]Event, 0, len(sd.Messages))
		for _, msg := range sd.Messages {
			events = append(events, Event{Kind: EventMessage, Message: msg})
		}
	}

	boxSidePad, boxRightExtra := applyBoxSpacing(sd, layout, events)
	if layout.totalWidth > maxSequenceWidth {
		return "", diagram.ErrQuotaExceeded
	}

	if gutter := (fragmentDepth(events) - 1) * frameIndent; gutter > 0 {
		shiftLayoutRight(layout, gutter)
	}
	if gutter := noteLeftGutter(events, layout); gutter > 0 {
		shiftLayoutRight(layout, gutter)
	}
	if layout.totalWidth > maxSequenceWidth {
		return "", diagram.ErrQuotaExceeded
	}

	spans := boxSpans(sd, layout, boxSidePad, boxRightExtra)
	for _, s := range spans {
		if s.right >= maxSequenceWidth {
			return "", diagram.ErrQuotaExceeded
		}
	}

	lines := make([]string, 0, 4+len(events)*2)

	lines = append(lines, buildLine(sd.Participants, layout, func(i int) string {
		return string(chars.TopLeft) + strings.Repeat(string(chars.Horizontal), layout.participantWidths[i]) + string(chars.TopRight)
	}))

	lines = append(lines, buildLine(sd.Participants, layout, func(i int) string {
		w := layout.participantWidths[i]
		labelLen := displayWidth(sd.Participants[i].Label)
		pad := (w - labelLen) / 2
		return string(chars.Vertical) + strings.Repeat(" ", pad) + sd.Participants[i].Label +
			strings.Repeat(" ", w-pad-labelLen) + string(chars.Vertical)
	}))

	lines = append(lines, buildLine(sd.Participants, layout, func(i int) string {
		w := layout.participantWidths[i]
		return string(chars.BottomLeft) + strings.Repeat(string(chars.Horizontal), w/2) +
			string(chars.TeeDown) + strings.Repeat(string(chars.Horizontal), w-w/2-1) +
			string(chars.BottomRight)
	}))

	act := newLifelineState(sd)
	bodyLines, err := renderEvents(events, layout, chars, act)
	if err != nil {
		return "", err
	}
	lines = append(lines, bodyLines...)
	lines = append(lines, buildLifeline(layout, chars, act))

	if len(spans) > 0 {
		for i, line := range lines {
			lines[i] = overlayBoxSides(line, spans, chars)
		}
		lines = append([]string{boxBorder(spans, chars, true)}, lines...)
		lines = append(lines, boxBorder(spans, chars, false))
	}

	totalBytes := 0
	for _, l := range lines {
		totalBytes += len(l) + 1
		if totalBytes > maxSequenceOutputBytes {
			return "", diagram.ErrQuotaExceeded
		}
	}

	return strings.Join(lines, "\n") + "\n", nil
}

type boxSpan struct {
	title       string
	left, right int
}

func applyBoxSpacing(sd *Diagram, layout *diagramLayout, events []Event) (int, []int) {
	rightExtra := make([]int, len(sd.Boxes))
	if len(sd.Boxes) == 0 {
		return 0, rightExtra
	}

	sidePad := 2 + max(0, fragmentDepth(events)-1)*frameIndent

	starts := map[int]int{}
	ends := map[int]int{}
	for bi, b := range sd.Boxes {
		starts[b.First] += sidePad

		need := frameLabelInset + displayWidth(b.Title) + 4
		got := boxInnerWidth(b, layout) + 2*sidePad
		rightExtra[bi] = max(0, need-got)

		boxRight := boxRightEdge(b, layout) + sidePad
		for _, ev := range events {
			m := ev.Message
			if ev.Kind != EventMessage || m == nil || m.From != m.To {
				continue
			}
			if m.From.Index < b.First || m.From.Index > b.Last {
				continue
			}
			labelW := displayWidth(m.Label)
			if sd.Autonumber {
				labelW += 4
			}
			extent := layout.participantCenters[m.From.Index] +
				max(layout.selfMessageWidth+1, labelLeftMargin+labelW)
			rightExtra[bi] = max(rightExtra[bi], extent-boxRight+1)
		}

		ends[b.Last] += sidePad + rightExtra[bi]
	}

	extra := 0
	for i := range layout.participantCenters {
		extra += starts[i]
		layout.participantCenters[i] += extra
		extra += ends[i]
	}
	layout.totalWidth += extra
	return sidePad, rightExtra
}

func boxInnerWidth(b *Box, layout *diagramLayout) int {
	return boxRightEdge(b, layout) - boxLeftEdge(b, layout) + 1
}

func boxLeftEdge(b *Box, layout *diagramLayout) int {
	return layout.participantCenters[b.First] - (layout.participantWidths[b.First]+boxBorderWidth)/2
}

func boxRightEdge(b *Box, layout *diagramLayout) int {
	return layout.participantCenters[b.Last] - (layout.participantWidths[b.Last]+boxBorderWidth)/2 +
		layout.participantWidths[b.Last] + boxBorderWidth - 1
}

func boxSpans(sd *Diagram, layout *diagramLayout, sidePad int, rightExtra []int) []boxSpan {
	spans := make([]boxSpan, 0, len(sd.Boxes))
	for bi, b := range sd.Boxes {
		if b.First < 0 || b.Last >= len(layout.participantCenters) || b.First > b.Last {
			continue
		}
		spans = append(spans, boxSpan{
			title: b.Title,
			left:  boxLeftEdge(b, layout) - sidePad,
			right: boxRightEdge(b, layout) + sidePad + rightExtra[bi],
		})
	}
	return spans
}

func boxBorder(spans []boxSpan, chars BoxChars, top bool) string {
	width := 0
	for _, s := range spans {
		width = max(width, s.right+1)
	}
	line := make([]textCell, width)
	for i := range line {
		line[i] = cellRune(' ')
	}
	for _, s := range spans {
		if s.left < 0 || s.left > s.right || s.right >= len(line) {
			continue
		}
		leftCorner, rightCorner := chars.BottomLeft, chars.BottomRight
		if top {
			leftCorner, rightCorner = chars.TopLeft, chars.TopRight
		}
		line[s.left] = cellRune(leftCorner)
		for c := s.left + 1; c < s.right; c++ {
			line[c] = cellRune(chars.Horizontal)
		}
		line[s.right] = cellRune(rightCorner)
		if top && s.title != "" {
			putTextBefore(line, s.left+frameLabelInset, " "+s.title+" ", s.right)
		}
	}
	return trimCells(line)
}

func overlayBoxSides(line string, spans []boxSpan, chars BoxChars) string {
	width := 0
	for _, s := range spans {
		width = max(width, s.right+1)
	}
	r := padRunes(line, width)
	for _, s := range spans {
		if s.left < 0 || s.left > s.right || s.right >= len(r) {
			continue
		}
		for _, c := range []int{s.left, s.right} {
			if isRuneCell(r[c], ' ') {
				r[c] = cellRune(chars.Vertical)
			} else if isRuneCell(r[c], chars.Horizontal) || isRuneCell(r[c], chars.DottedLine) {
				r[c] = cellRune(chars.Cross)
			}
		}
	}
	return trimCells(r)
}

func renderEvents(events []Event, layout *diagramLayout, chars BoxChars, act *lifelineState) ([]string, error) {
	var lines []string
	totalBytes := 0
	emit := func(rows ...string) error {
		for _, l := range rows {
			out := act.overlay(l, layout, chars, -1, -1)
			totalBytes += len(out) + 1
			if totalBytes > maxSequenceOutputBytes {
				return diagram.ErrQuotaExceeded
			}
			lines = append(lines, out)
		}
		return nil
	}
	emitNote := func(n *Note) error {
		nl, nr := noteBoxColumns(n, layout)
		for _, l := range renderNote(n, layout, chars, act) {
			out := act.overlay(l, layout, chars, nl, nr)
			totalBytes += len(out) + 1
			if totalBytes > maxSequenceOutputBytes {
				return diagram.ErrQuotaExceeded
			}
			lines = append(lines, out)
		}
		return nil
	}

	for i := 0; i < len(events); {
		ev := events[i]
		switch ev.Kind {
		case EventFragmentStart:
			end := matchingFragmentEnd(events, i)
			fragLines, err := wrapFragment(ev.Fragment, events[i+1:end], layout, chars, act)
			if err != nil {
				return nil, err
			}
			for _, fl := range fragLines {
				totalBytes += len(fl) + 1
				if totalBytes > maxSequenceOutputBytes {
					return nil, diagram.ErrQuotaExceeded
				}
			}
			lines = append(lines, fragLines...)
			i = end + 1
		case EventActivate, EventDeactivate, EventCreate, EventDestroy:
			act.apply(ev)
			i++
		case EventFragmentEnd, EventFragmentDivider:
			i++
		case EventNote:
			for s := 0; s < layout.messageSpacing; s++ {
				if err := emit(buildLifeline(layout, chars, act)); err != nil {
					return nil, err
				}
			}
			if err := emitNote(ev.Note); err != nil {
				return nil, err
			}
			i++
		case EventMessage:
			msg := ev.Message
			for s := 0; s < layout.messageSpacing; s++ {
				if err := emit(buildLifeline(layout, chars, act)); err != nil {
					return nil, err
				}
			}
			if msg.From == msg.To {
				if err := emit(renderSelfMessage(msg, layout, chars, act)...); err != nil {
					return nil, err
				}
			} else {
				if err := emit(renderMessage(msg, layout, chars, act)...); err != nil {
					return nil, err
				}
			}
			i++
		}
	}
	return lines, nil
}

type lifelineState struct {
	depth   map[*Participant]int
	unborn  map[*Participant]bool
	dead    map[*Participant]bool
	crossed map[*Participant]bool
	byIndex []*Participant
}

func newLifelineState(sd *Diagram) *lifelineState {
	l := &lifelineState{
		depth:   map[*Participant]int{},
		unborn:  map[*Participant]bool{},
		dead:    map[*Participant]bool{},
		crossed: map[*Participant]bool{},
		byIndex: sd.Participants,
	}
	for _, p := range sd.Created {
		l.unborn[p] = true
	}
	return l
}

func (a *lifelineState) glyph(i int, chars BoxChars) rune {
	if i >= len(a.byIndex) {
		return chars.Vertical
	}
	p := a.byIndex[i]
	switch {
	case a.unborn[p]:
		return ' '
	case a.dead[p]:
		if a.crossed[p] {
			return ' '
		}
		a.crossed[p] = true
		return chars.CrossHead
	case a.depth[p] > 0:
		return chars.ActiveVertical
	}
	return chars.Vertical
}

func (a *lifelineState) apply(ev Event) {
	switch ev.Kind {
	case EventActivate:
		a.depth[ev.Participant]++
	case EventDeactivate:
		if a.depth[ev.Participant] > 1 {
			a.depth[ev.Participant]--
		} else {
			delete(a.depth, ev.Participant)
		}
	case EventCreate:
		delete(a.unborn, ev.Participant)
	case EventDestroy:
		a.dead[ev.Participant] = true
		delete(a.depth, ev.Participant)
	case EventMessage, EventFragmentStart, EventFragmentDivider, EventFragmentEnd, EventNote:
	}
}

func (a *lifelineState) overlay(line string, layout *diagramLayout, chars BoxChars, skipFrom, skipTo int) string {
	if len(a.depth) == 0 {
		return line
	}
	var r []textCell
	for p, d := range a.depth {
		if d == 0 || a.dead[p] || a.unborn[p] || p.Index >= len(layout.participantCenters) {
			continue
		}
		c := layout.participantCenters[p.Index]
		if c >= skipFrom && c <= skipTo {
			continue
		}
		if r == nil {
			r = padRunes(line, max(layout.totalWidth+1, displayWidth(line)))
		}
		if c >= len(r) {
			continue
		}
		switch {
		case isRuneCell(r[c], chars.Vertical):
			r[c] = cellRune(chars.ActiveVertical)
		case isRuneCell(r[c], chars.TeeRight):
			r[c] = cellRune(chars.ActiveTeeRight)
		case isRuneCell(r[c], chars.TeeLeft):
			r[c] = cellRune(chars.ActiveTeeLeft)
		case isRuneCell(r[c], chars.Cross):
			r[c] = cellRune(chars.ActiveCross)
		}
	}
	if r == nil {
		return line
	}
	return trimCells(r)
}

func fragmentDepth(events []Event) int {
	maxDepth, cur := 0, 0
	for _, ev := range events {
		switch ev.Kind {
		case EventFragmentStart:
			cur++
			if cur > maxDepth {
				maxDepth = cur
			}
		case EventFragmentEnd:
			cur--
		case EventMessage, EventFragmentDivider, EventNote, EventActivate, EventDeactivate, EventCreate, EventDestroy:
		}
	}
	return maxDepth
}

func matchingFragmentEnd(events []Event, start int) int {
	depth := 0
	for i := start; i < len(events); i++ {
		switch events[i].Kind {
		case EventFragmentStart:
			depth++
		case EventFragmentEnd:
			depth--
			if depth == 0 {
				return i
			}
		case EventMessage, EventFragmentDivider, EventNote, EventActivate, EventDeactivate, EventCreate, EventDestroy:
		}
	}
	return len(events)
}

func shiftLayoutRight(layout *diagramLayout, n int) {
	for i := range layout.participantCenters {
		layout.participantCenters[i] += n
	}
	layout.totalWidth += n
}

func noteLeftGutter(events []Event, layout *diagramLayout) int {
	gutter, depth := 0, 0
	for _, ev := range events {
		switch ev.Kind {
		case EventFragmentStart:
			depth++
		case EventFragmentEnd:
			depth--
		case EventNote:
			left, _ := noteBoxColumns(ev.Note, layout)
			extra := 0
			if depth > 0 {
				extra = 1 + (depth-1)*frameIndent
			}
			if need := -left + extra; need > gutter {
				gutter = need
			}
		case EventMessage, EventFragmentDivider, EventActivate, EventDeactivate, EventCreate, EventDestroy:
		}
	}
	return gutter
}

func noteText(note *Note) string {
	text := note.Text
	for _, br := range []string{"<br/>", "<br />", "<br>"} {
		text = strings.ReplaceAll(text, br, " ")
	}
	return text
}

func noteBoxColumns(note *Note, layout *diagramLayout) (int, int) {
	boxW := displayWidth(noteText(note)) + 4
	centers := layout.participantCenters
	first := centers[note.Participants[0].Index]
	last := centers[note.Participants[len(note.Participants)-1].Index]

	switch note.Placement {
	case NoteRightOf:
		left := first + 2
		return left, left + boxW - 1
	case NoteLeftOf:
		right := first - 2
		return right - boxW + 1, right
	case NoteOver:
		fallthrough
	default:
		lo, hi := first, last
		if hi < lo {
			lo, hi = hi, lo
		}
		left, right := lo-1, hi+1
		if extra := boxW - (right - left + 1); extra > 0 {
			left -= extra / 2
			right += extra - extra/2
		}
		return left, right
	}
}

func renderNote(note *Note, layout *diagramLayout, chars BoxChars, st *lifelineState) []string {
	text := noteText(note)
	left, right := noteBoxColumns(note, layout)
	if left < 0 {
		left = 0
	}

	border := func(l, r rune) string {
		line := padRunes(buildLifeline(layout, chars, st), right+1)
		line[left] = cellRune(l)
		for c := left + 1; c < right; c++ {
			line[c] = cellRune(chars.Horizontal)
		}
		line[right] = cellRune(r)
		return trimCells(line)
	}

	mid := padRunes(buildLifeline(layout, chars, st), right+1)
	for c := left; c <= right; c++ {
		mid[c] = cellRune(' ')
	}
	mid[left] = cellRune(chars.Vertical)
	mid[right] = cellRune(chars.Vertical)
	inner := right - left - 1
	col := left + 1 + (inner-displayWidth(text))/2
	putText(mid, col, text)

	return []string{
		border(chars.TopLeft, chars.TopRight),
		trimCells(mid),
		border(chars.BottomLeft, chars.BottomRight),
	}
}

func wrapFragment(frag *Fragment, inner []Event, layout *diagramLayout, chars BoxChars, act *lifelineState) ([]string, error) {
	sections, dividerLabels := splitSections(inner)
	var body []string
	dividerAt := map[int]string{}
	for i, sec := range sections {
		if i > 0 {
			dividerAt[len(body)] = dividerLabels[i-1]
			body = append(body, "")
		}
		secLines, err := renderEvents(sec, layout, chars, act)
		if err != nil {
			return nil, err
		}
		body = append(body, secLines...)
	}
	body = append(body, buildLifeline(layout, chars, act))

	leftIdx, rightIdx := involvedParticipants(inner, layout)
	leftCol := layout.participantCenters[leftIdx] - frameIndent*(fragmentDepth(inner)+1)
	rightCol := layout.participantCenters[rightIdx] + frameIndent

	rd := 0
	for _, ev := range inner {
		switch ev.Kind {
		case EventFragmentStart:
			rd++
		case EventFragmentEnd:
			rd--
		case EventNote:
			nl, nr := noteBoxColumns(ev.Note, layout)
			if x := nl - 1 - rd*frameIndent; x < leftCol {
				leftCol = x
			}
			if x := nr + 1 + rd*frameIndent; x > rightCol {
				rightCol = x
			}
		case EventMessage, EventFragmentDivider, EventActivate, EventDeactivate, EventCreate, EventDestroy:
		}
	}
	if leftCol < 0 {
		leftCol = 0
	}

	for _, l := range body {
		if w := displayWidth(l) + 1; w > rightCol {
			rightCol = w
		}
	}

	label := frag.Type.String()
	if frag.Label != "" {
		label += " " + frag.Label
	}

	widen := func(text string) {
		if end := leftCol + frameLabelInset + displayWidth("["+text+"]") + 1; end > rightCol {
			rightCol = end
		}
	}
	widen(label)
	for _, l := range dividerLabels {
		if l != "" {
			widen(l)
		}
	}
	if rightCol >= maxSequenceWidth {
		return nil, diagram.ErrQuotaExceeded
	}

	out := make([]string, 0, len(body)+2)
	out = append(out, fragmentBorder(layout, chars, leftCol, rightCol, label, true, act))
	for idx, l := range body {
		if dl, ok := dividerAt[idx]; ok {
			out = append(out, fragmentDivider(layout, chars, leftCol, rightCol, dl, act))
		} else {
			out = append(out, overlayFrameSides(l, chars, leftCol, rightCol))
		}
	}
	out = append(out, fragmentBorder(layout, chars, leftCol, rightCol, "", false, act))
	return out, nil
}

func splitSections(inner []Event) ([][]Event, []string) {
	var sections [][]Event
	var labels []string
	cur := make([]Event, 0, len(inner))
	depth := 0
	for _, ev := range inner {
		switch ev.Kind {
		case EventFragmentStart:
			depth++
		case EventFragmentEnd:
			depth--
		case EventFragmentDivider:
			if depth == 0 {
				sections = append(sections, cur)
				labels = append(labels, ev.Fragment.Label)
				cur = []Event{}
				continue
			}
		case EventMessage, EventNote, EventActivate, EventDeactivate, EventCreate, EventDestroy:
		}
		cur = append(cur, ev)
	}
	return append(sections, cur), labels
}

func fragmentDivider(layout *diagramLayout, chars BoxChars, leftCol, rightCol int, label string, st *lifelineState) string {
	line := padRunes(buildLifeline(layout, chars, st), rightCol+1)
	line[leftCol] = cellRune(chars.TeeRight)
	for c := leftCol + 1; c < rightCol; c++ {
		line[c] = cellRune(chars.DottedLine)
	}
	line[rightCol] = cellRune(chars.TeeLeft)
	if label != "" {
		putTextBefore(line, leftCol+frameLabelInset, "["+label+"]", rightCol)
	}
	return trimCells(line)
}

func involvedParticipants(events []Event, layout *diagramLayout) (int, int) {
	minIdx, maxIdx := -1, -1
	note := func(idx int) {
		if minIdx == -1 || idx < minIdx {
			minIdx = idx
		}
		if maxIdx == -1 || idx > maxIdx {
			maxIdx = idx
		}
	}
	for _, ev := range events {
		if ev.Kind == EventMessage {
			note(ev.Message.From.Index)
			note(ev.Message.To.Index)
		}
	}
	if minIdx == -1 {
		return 0, len(layout.participantCenters) - 1
	}
	return minIdx, maxIdx
}

func fragmentBorder(layout *diagramLayout, chars BoxChars, leftCol, rightCol int, label string, top bool, st *lifelineState) string {
	line := padRunes(buildLifeline(layout, chars, st), rightCol+1)

	leftCorner, rightCorner := chars.BottomLeft, chars.BottomRight
	if top {
		leftCorner, rightCorner = chars.TopLeft, chars.TopRight
	}
	line[leftCol] = cellRune(leftCorner)
	for c := leftCol + 1; c < rightCol; c++ {
		line[c] = cellRune(chars.Horizontal)
	}
	line[rightCol] = cellRune(rightCorner)

	if label != "" {
		putTextBefore(line, leftCol+frameLabelInset, "["+label+"]", rightCol)
	}
	return trimCells(line)
}

func overlayFrameSides(line string, chars BoxChars, leftCol, rightCol int) string {
	r := padRunes(line, rightCol+1)
	r[leftCol] = cellRune(chars.Vertical)
	r[rightCol] = cellRune(chars.Vertical)
	return trimCells(r)
}

func padRunes(s string, width int) []textCell {
	r := textCells(s)
	for len(r) < width {
		r = append(r, cellRune(' '))
	}
	return r
}

func buildLine(participants []*Participant, layout *diagramLayout, draw func(int) string) string {
	var sb strings.Builder
	for i := range participants {
		boxWidth := layout.participantWidths[i] + boxBorderWidth
		left := layout.participantCenters[i] - boxWidth/2

		needed := left - displayWidth(sb.String())
		if needed > 0 {
			sb.WriteString(strings.Repeat(" ", needed))
		}
		sb.WriteString(draw(i))
	}
	return trimCells(textCells(sb.String()))
}

func buildLifeline(layout *diagramLayout, chars BoxChars, st *lifelineState) string {
	line := make([]textCell, layout.totalWidth+1)
	for i := range line {
		line[i] = cellRune(' ')
	}
	for i, c := range layout.participantCenters {
		if c >= len(line) {
			continue
		}
		line[c] = cellRune(chars.Vertical)
		if st != nil {
			line[c] = cellRune(st.glyph(i, chars))
		}
	}
	return trimCells(line)
}

func renderMessage(msg *Message, layout *diagramLayout, chars BoxChars, st *lifelineState) []string {
	var lines []string
	from, to := layout.participantCenters[msg.From.Index], layout.participantCenters[msg.To.Index]

	label := msg.Label
	if msg.Number > 0 {
		label = fmt.Sprintf("%d. %s", msg.Number, msg.Label)
	}

	if label != "" {
		start := min(from, to) + labelLeftMargin
		labelWidth := displayWidth(label)
		w := max(layout.totalWidth, start+labelWidth) + labelBufferSpace
		line := padRunes(buildLifeline(layout, chars, st), w)

		putText(line, start, label)
		lines = append(lines, trimCells(line))
	}

	line := padRunes(buildLifeline(layout, chars, st), layout.totalWidth+1)
	style := cellRune(chars.SolidLine)
	if msg.ArrowType.isDotted() {
		style = cellRune(chars.DottedLine)
	}

	if from < to {
		drawForwardMessage(line, from, to, style, msg.ArrowType, chars)
	} else {
		drawBackwardMessage(line, from, to, style, msg.ArrowType, chars)
	}
	if msg.CentralFrom {
		line[from] = cellRune(chars.Circle)
	}
	if msg.CentralTo {
		line[to] = cellRune(chars.Circle)
	}
	lines = append(lines, trimCells(line))
	return lines
}

func drawForwardMessage(line []textCell, from, to int, style textCell, arrow ArrowType, chars BoxChars) {
	line[from] = cellRune(chars.TeeRight)
	for i := from + 1; i < to; i++ {
		line[i] = style
	}
	if head, ok := arrow.head(chars, true); ok {
		line[to-1] = cellRune(head)
	}
	if arrow.isBidirectional() {
		line[from+1] = cellRune(chars.ArrowLeft)
	}
	line[to] = cellRune(chars.Vertical)
}

func drawBackwardMessage(line []textCell, from, to int, style textCell, arrow ArrowType, chars BoxChars) {
	line[to] = cellRune(chars.Vertical)
	line[to+1] = style
	if head, ok := arrow.head(chars, false); ok {
		line[to+1] = cellRune(head)
	}
	for i := to + 2; i < from; i++ {
		line[i] = style
	}
	if arrow.isBidirectional() {
		line[from-1] = cellRune(chars.ArrowRight)
	}
	line[from] = cellRune(chars.TeeLeft)
}

func renderSelfMessage(msg *Message, layout *diagramLayout, chars BoxChars, st *lifelineState) []string {
	var lines []string
	center := layout.participantCenters[msg.From.Index]
	width := layout.selfMessageWidth

	ensureWidth := func(l string) []textCell {
		return padRunes(l, layout.totalWidth+width+1)
	}

	label := msg.Label
	if msg.Number > 0 {
		label = fmt.Sprintf("%d. %s", msg.Number, msg.Label)
	}

	if label != "" {
		start := center + labelLeftMargin
		labelWidth := displayWidth(label)
		needed := start + labelWidth + labelBufferSpace
		line := padRunes(buildLifeline(layout, chars, st), needed)
		putText(line, start, label)
		lines = append(lines, trimCells(line))
	}

	style := cellRune(chars.Horizontal)
	if msg.ArrowType.isDotted() {
		style = cellRune(chars.DottedLine)
	}

	l1 := ensureWidth(buildLifeline(layout, chars, st))
	l1[center] = cellRune(chars.TeeRight)
	if msg.CentralFrom {
		l1[center] = cellRune(chars.Circle)
	}
	for i := 1; i < width; i++ {
		l1[center+i] = style
	}
	l1[center+width-1] = cellRune(chars.SelfTopRight)
	lines = append(lines, trimCells(l1))

	l2 := ensureWidth(buildLifeline(layout, chars, st))
	l2[center+width-1] = cellRune(chars.Vertical)
	lines = append(lines, trimCells(l2))

	l3 := ensureWidth(buildLifeline(layout, chars, st))
	l3[center] = cellRune(chars.Vertical)
	if msg.CentralTo {
		l3[center] = cellRune(chars.Circle)
	}
	l3[center+1] = style
	if head, ok := msg.ArrowType.head(chars, false); ok {
		l3[center+1] = cellRune(head)
	}
	for i := 2; i < width-1; i++ {
		l3[center+i] = style
	}
	l3[center+width-1] = cellRune(chars.SelfBottom)
	lines = append(lines, trimCells(l3))

	return lines
}

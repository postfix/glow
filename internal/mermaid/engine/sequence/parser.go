package sequence

import (
	"fmt"
	"regexp"
	"strings"

	"charm.land/glow/v3/internal/mermaid/engine/diagram"
)

// SequenceDiagramKeyword is the Mermaid header keyword for sequence diagrams.
const (
	SequenceDiagramKeyword  = "sequenceDiagram"
	maxSequenceLogicalLines = 512
)

var (
	participantRegex     = regexp.MustCompile(`(?i)^\s*(?:participant|actor)\s+(.+)$`)
	participantAsRegex   = regexp.MustCompile(`(?i)^(.*?\S)\s+as\s+(.+)$`)
	fragmentKeywordRegex = regexp.MustCompile(`(?i)^(loop|opt|alt|par|critical|break|rect|else|and|option|end)\b`)
	arrowTokens          = []string{"<<-->>", "<<->>", "-->>", "--x", "--)", "-->", "->>", "-x", "-)", "->"}
	autonumberRegex      = regexp.MustCompile(`(?i)^\s*autonumber\s*$`)
	fragmentStartRegex   = regexp.MustCompile(`(?i)^\s*(loop|opt|alt|par|critical|break|rect)\b\s*(.*)$`)
	fragmentDividerRegex = regexp.MustCompile(`(?i)^\s*(else|and|option)\b\s*(.*)$`)
	rectColorRegex       = regexp.MustCompile(`(?i)^\s*rgba?\([^)]*\)\s*`)
	fragmentEndRegex     = regexp.MustCompile(`(?i)^\s*end\s*$`)
	boxStartRegex        = regexp.MustCompile(`(?i)^\s*box(?:\s+(.*))?$`)
	boxColorFuncRegex    = regexp.MustCompile(`(?i)^(?:rgba?|hsla?)\s*\([^)]*\)`)
	boxHexColorRegex     = regexp.MustCompile(`^#[0-9a-fA-F]{3,8}\b`)
	activationRegex      = regexp.MustCompile(`(?i)^\s*(activate|deactivate)\s+(.+)$`)
	createRegex          = regexp.MustCompile(`(?i)^\s*create\s+(participant|actor)\s+(.+)$`)
	destroyRegex         = regexp.MustCompile(`(?i)^\s*destroy\s+(.+)$`)
	brTagRegex           = regexp.MustCompile(`(?i)<br\s*/?>`)
	noteRegex            = regexp.MustCompile(`(?i)^\s*note\s+(right of|left of|over)\s+([^:]+?)\s*:\s*(.*)$`)
)

// Diagram represents a parsed Mermaid sequence diagram.
type Diagram struct {
	Participants []*Participant
	Messages     []*Message
	Events       []Event
	Autonumber   bool
	Boxes        []*Box
	Created      []*Participant
}

// Box represents a participant group declared with `box ... end`.
type Box struct {
	Title       string
	First, Last int
}

// FragmentType identifies a control-flow fragment block.
type FragmentType int

// Fragment types supported by the sequence diagram parser.
const (
	FragmentLoop FragmentType = iota
	FragmentOpt
	FragmentAlt
	FragmentPar
	FragmentCritical
	FragmentBreak
	FragmentRect
)

// String returns the canonical Mermaid keyword for the fragment type.
func (f FragmentType) String() string {
	switch f {
	case FragmentLoop:
		return "loop"
	case FragmentOpt:
		return "opt"
	case FragmentAlt:
		return "alt"
	case FragmentPar:
		return "par"
	case FragmentCritical:
		return "critical"
	case FragmentBreak:
		return "break"
	case FragmentRect:
		return "rect"
	default:
		return fmt.Sprintf("FragmentType(%d)", int(f))
	}
}

var fragmentKeywords = map[string]FragmentType{
	"loop": FragmentLoop, "opt": FragmentOpt, "alt": FragmentAlt,
	"par": FragmentPar, "critical": FragmentCritical,
	"break": FragmentBreak, "rect": FragmentRect,
}

var dividerKeywords = map[string]FragmentType{
	"else": FragmentAlt, "and": FragmentPar, "option": FragmentCritical,
}

// Fragment describes a control-flow block opener or divider.
type Fragment struct {
	Type  FragmentType
	Label string
}

// EventKind tags each Event in the diagram body.
type EventKind int

// Event kinds produced during sequence diagram parsing.
const (
	EventMessage EventKind = iota
	EventFragmentStart
	EventFragmentDivider
	EventFragmentEnd
	EventNote
	EventActivate
	EventDeactivate
	EventCreate
	EventDestroy
)

// String returns a human-readable label for the event kind.
func (k EventKind) String() string {
	switch k {
	case EventMessage:
		return "message"
	case EventFragmentStart:
		return "fragment-start"
	case EventFragmentDivider:
		return "fragment-divider"
	case EventFragmentEnd:
		return "fragment-end"
	case EventNote:
		return "note"
	case EventActivate:
		return "activate"
	case EventDeactivate:
		return "deactivate"
	case EventCreate:
		return "create"
	case EventDestroy:
		return "destroy"
	default:
		return fmt.Sprintf("EventKind(%d)", int(k))
	}
}

// Event is one item in a sequence diagram body.
type Event struct {
	Kind        EventKind
	Message     *Message
	Fragment    *Fragment
	Note        *Note
	Participant *Participant
}

// NotePlacement describes where a note sits relative to participant lifelines.
type NotePlacement int

// Note placement variants.
const (
	NoteOver NotePlacement = iota
	NoteLeftOf
	NoteRightOf
)

// Note is an annotation box in a sequence diagram.
type Note struct {
	Placement    NotePlacement
	Participants []*Participant
	Text         string
}

// Participant represents a sequence diagram lifeline actor/participant.
type Participant struct {
	ID       string
	Label    string
	Index    int
	declared bool
}

// Message represents a message arrow between two participants.
type Message struct {
	From        *Participant
	To          *Participant
	Label       string
	ArrowType   ArrowType
	CentralFrom bool
	CentralTo   bool
	Number      int
}

// ArrowType identifies the style of a sequence message arrow.
type ArrowType int

// Arrow types supported in sequence diagrams.
const (
	SolidArrow ArrowType = iota
	DottedArrow
	SolidOpen
	DottedOpen
	SolidCross
	DottedCross
	SolidPoint
	DottedPoint
	BidirectionalSolid
	BidirectionalDotted
)

func (a ArrowType) isDotted() bool {
	switch a {
	case DottedArrow, DottedOpen, DottedCross, DottedPoint, BidirectionalDotted:
		return true
	case SolidArrow, SolidOpen, SolidCross, SolidPoint, BidirectionalSolid:
		return false
	default:
		return false
	}
}

func (a ArrowType) isBidirectional() bool {
	return a == BidirectionalSolid || a == BidirectionalDotted
}

func (a ArrowType) head(chars BoxChars, rightward bool) (rune, bool) {
	switch a {
	case SolidArrow, DottedArrow, BidirectionalSolid, BidirectionalDotted:
		if rightward {
			return chars.ArrowRight, true
		}
		return chars.ArrowLeft, true
	case SolidCross, DottedCross:
		return chars.CrossHead, true
	case SolidPoint, DottedPoint:
		if rightward {
			return chars.PointRight, true
		}
		return chars.PointLeft, true
	case SolidOpen, DottedOpen:
		return 0, false
	default:
		return 0, false
	}
}

// String returns a descriptive name for the arrow type.
func (a ArrowType) String() string {
	switch a {
	case SolidArrow:
		return "solid"
	case DottedArrow:
		return "dotted"
	case SolidOpen:
		return "solid-open"
	case DottedOpen:
		return "dotted-open"
	case SolidCross:
		return "solid-cross"
	case DottedCross:
		return "dotted-cross"
	case SolidPoint:
		return "solid-point"
	case DottedPoint:
		return "dotted-point"
	case BidirectionalSolid:
		return "bidirectional-solid"
	case BidirectionalDotted:
		return "bidirectional-dotted"
	default:
		return fmt.Sprintf("ArrowType(%d)", int(a))
	}
}

// IsSequenceDiagram reports whether input begins with a sequenceDiagram header.
func IsSequenceDiagram(input string) bool {
	lines := strings.Split(input, "\n")
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "%%") {
			continue
		}
		return hasSequenceKeyword(trimmed)
	}
	return false
}

func hasSequenceKeyword(line string) bool {
	lower := strings.ToLower(strings.TrimSpace(line))
	kw := strings.ToLower(SequenceDiagramKeyword)
	if !strings.HasPrefix(lower, kw) {
		return false
	}
	rest := lower[len(kw):]
	return rest == "" || rest[0] == ' ' || rest[0] == '\t'
}

// Parse parses a Mermaid sequenceDiagram into a Diagram model.
func Parse(input string) (*Diagram, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return nil, fmt.Errorf("empty input")
	}

	rawLines := diagram.SplitLines(input)
	if len(rawLines) > maxSequenceLogicalLines {
		return nil, diagram.ErrQuotaExceeded
	}
	lines := diagram.RemoveComments(rawLines)
	if len(lines) == 0 {
		return nil, fmt.Errorf("no content found")
	}

	if !hasSequenceKeyword(strings.TrimSpace(lines[0])) {
		return nil, fmt.Errorf("expected %q keyword", SequenceDiagramKeyword)
	}
	lines = lines[1:]

	sd := &Diagram{
		Participants: []*Participant{},
		Messages:     []*Message{},
	}
	participantMap := make(map[string]*Participant)
	var openFragments []FragmentType
	var openBox *Box
	active := map[*Participant]int{}
	var pendingCreate, pendingDestroy *Participant
	var createLine, destroyLine int

	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}

		if openBox != nil {
			if err := sd.parseBoxLine(trimmed, i+2, &openBox, participantMap); err != nil {
				return nil, err
			}
			continue
		}

		if autonumberRegex.MatchString(trimmed) {
			sd.Autonumber = true
			continue
		}

		if m := boxStartRegex.FindStringSubmatch(trimmed); m != nil {
			openBox = &Box{Title: parseBoxTitle(m[1]), First: -1}
			sd.Boxes = append(sd.Boxes, openBox)
			continue
		}

		if handled, err := sd.parseNoteLine(trimmed, i+2, participantMap); err != nil {
			return nil, err
		} else if handled {
			continue
		}

		if _, matched, err := sd.parseParticipant(trimmed, participantMap); err != nil {
			return nil, fmt.Errorf("line %d: %w", i+2, err)
		} else if matched {
			continue
		}

		if matched, err := sd.parseMessageAndLifecycle(trimmed, i+2, participantMap, active, &pendingCreate, &createLine, &pendingDestroy, &destroyLine); err != nil {
			return nil, err
		} else if matched {
			continue
		}

		if handled, err := sd.parseControlLine(trimmed, i+2, participantMap, &pendingCreate, &createLine, &pendingDestroy, &destroyLine, active, &openFragments); err != nil {
			return nil, err
		} else if handled {
			continue
		}

		return nil, fmt.Errorf("line %d: invalid syntax: %q", i+2, trimmed)
	}

	if err := validateSequenceEndState(sd, pendingCreate, createLine, pendingDestroy, destroyLine, openBox, openFragments); err != nil {
		return nil, err
	}

	kept := sd.Boxes[:0]
	for _, b := range sd.Boxes {
		if b.First >= 0 {
			kept = append(kept, b)
		}
	}
	sd.Boxes = kept

	return sd, nil
}

func (sd *Diagram) parseBoxLine(trimmed string, lineNum int, openBox **Box, participantMap map[string]*Participant) error {
	if fragmentEndRegex.MatchString(trimmed) {
		*openBox = nil
		return nil
	}
	if boxStartRegex.MatchString(trimmed) {
		return fmt.Errorf("line %d: boxes cannot nest", lineNum)
	}
	p, matched, err := sd.parseParticipant(trimmed, participantMap)
	if err != nil {
		return fmt.Errorf("line %d: %w", lineNum, err)
	}
	if !matched {
		return fmt.Errorf("line %d: only participant declarations are allowed inside a box: %q", lineNum, trimmed)
	}
	if (*openBox).First == -1 {
		(*openBox).First = p.Index
		(*openBox).Last = p.Index
	} else {
		(*openBox).First = min((*openBox).First, p.Index)
		(*openBox).Last = max((*openBox).Last, p.Index)
	}
	return nil
}

func (sd *Diagram) parseNoteLine(trimmed string, lineNum int, participantMap map[string]*Participant) (bool, error) {
	m := noteRegex.FindStringSubmatch(trimmed)
	if m == nil {
		return false, nil
	}
	placement := NoteOver
	switch strings.ToLower(m[1]) {
	case "left of":
		placement = NoteLeftOf
	case "right of":
		placement = NoteRightOf
	}
	var parts []*Participant
	for _, id := range strings.Split(m[2], ",") {
		id = strings.Trim(strings.TrimSpace(id), `"`)
		if id != "" {
			parts = append(parts, sd.getParticipant(id, participantMap))
		}
	}
	if len(parts) == 0 {
		return false, fmt.Errorf("line %d: note without a participant", lineNum)
	}
	text := strings.TrimSpace(m[3])
	for _, pre := range []string{"nowrap:", "wrap:"} {
		if strings.HasPrefix(strings.ToLower(text), pre) {
			text = strings.TrimSpace(text[len(pre):])
			break
		}
	}
	sd.Events = append(sd.Events, Event{
		Kind: EventNote,
		Note: &Note{Placement: placement, Participants: parts, Text: text},
	})
	return true, nil
}

func (sd *Diagram) parseMessageAndLifecycle(
	trimmed string,
	lineNum int,
	participantMap map[string]*Participant,
	active map[*Participant]int,
	pendingCreate **Participant,
	createLine *int,
	pendingDestroy **Participant,
	destroyLine *int,
) (bool, error) {
	msgIdx := len(sd.Events)
	matched, err := sd.parseMessageEvent(trimmed, participantMap, active)
	if err != nil {
		return false, fmt.Errorf("line %d: %w", lineNum, err)
	}
	if !matched {
		return false, nil
	}
	msg := sd.Events[msgIdx].Message
	if p := *pendingCreate; p != nil {
		*pendingCreate = nil
		if msg.To != p {
			return false, fmt.Errorf("line %d: the created participant %q must receive the message that creates it", *createLine, p.ID)
		}
		sd.Events = append(sd.Events, Event{})
		copy(sd.Events[msgIdx+1:], sd.Events[msgIdx:])
		sd.Events[msgIdx] = Event{Kind: EventCreate, Participant: p}
	}
	if p := *pendingDestroy; p != nil {
		*pendingDestroy = nil
		if msg.From != p && msg.To != p {
			return false, fmt.Errorf("line %d: the destroyed participant %q is not involved in the following message", *destroyLine, p.ID)
		}
		sd.Events = append(sd.Events, Event{Kind: EventDestroy, Participant: p})
	}
	return true, nil
}

func (sd *Diagram) parseControlLine(
	trimmed string,
	lineNum int,
	participantMap map[string]*Participant,
	pendingCreate **Participant,
	createLine *int,
	pendingDestroy **Participant,
	destroyLine *int,
	active map[*Participant]int,
	openFragments *[]FragmentType,
) (bool, error) {
	if m := createRegex.FindStringSubmatch(trimmed); m != nil {
		if name, ok := parseName(nameBeforeAlias(m[2])); ok && participantMap[name] != nil {
			return false, fmt.Errorf("line %d: cannot create participant %q: the id already exists, use an \"as\" alias for a distinct participant", lineNum, name)
		}
		p, err := sd.declareParticipant(m[2], participantMap)
		if err != nil {
			return false, fmt.Errorf("line %d: %w", lineNum, err)
		}
		*pendingCreate, *createLine = p, lineNum
		sd.Created = append(sd.Created, p)
		return true, nil
	}
	if m := destroyRegex.FindStringSubmatch(trimmed); m != nil {
		name, nameOK := parseName(m[1])
		if !nameOK {
			return false, fmt.Errorf("line %d: invalid participant name %q", lineNum, m[1])
		}
		p, exists := participantMap[name]
		if !exists {
			return false, fmt.Errorf("line %d: cannot destroy unknown participant %q", lineNum, name)
		}
		*pendingDestroy, *destroyLine = p, lineNum
		return true, nil
	}
	if m := activationRegex.FindStringSubmatch(trimmed); m != nil {
		return true, sd.parseActivationLine(m[1], m[2], lineNum, participantMap, active)
	}
	if match := fragmentStartRegex.FindStringSubmatch(trimmed); match != nil {
		fType := fragmentKeywords[strings.ToLower(match[1])]
		label := strings.TrimSpace(match[2])
		if fType == FragmentRect {
			label = strings.TrimSpace(rectColorRegex.ReplaceAllString(label, ""))
		}
		sd.Events = append(sd.Events, Event{
			Kind:     EventFragmentStart,
			Fragment: &Fragment{Type: fType, Label: label},
		})
		*openFragments = append(*openFragments, fType)
		return true, nil
	}
	if match := fragmentDividerRegex.FindStringSubmatch(trimmed); match != nil {
		want := dividerKeywords[strings.ToLower(match[1])]
		if len(*openFragments) == 0 || (*openFragments)[len(*openFragments)-1] != want {
			return false, fmt.Errorf("line %d: %q outside a matching %s block", lineNum, trimmed, want)
		}
		sd.Events = append(sd.Events, Event{
			Kind:     EventFragmentDivider,
			Fragment: &Fragment{Type: want, Label: strings.TrimSpace(match[2])},
		})
		return true, nil
	}
	if fragmentEndRegex.MatchString(trimmed) {
		if len(*openFragments) == 0 {
			return false, fmt.Errorf("line %d: %q without a matching fragment opener", lineNum, trimmed)
		}
		sd.Events = append(sd.Events, Event{Kind: EventFragmentEnd})
		*openFragments = (*openFragments)[:len(*openFragments)-1]
		return true, nil
	}
	return false, nil
}

func validateSequenceEndState(
	sd *Diagram,
	pendingCreate *Participant, createLine int,
	pendingDestroy *Participant, destroyLine int,
	openBox *Box,
	openFragments []FragmentType,
) error {
	if pendingCreate != nil {
		return fmt.Errorf("line %d: the created participant %q must be followed by a message involving it", createLine, pendingCreate.ID)
	}
	if pendingDestroy != nil {
		return fmt.Errorf("line %d: the destroyed participant %q must be followed by a message involving it", destroyLine, pendingDestroy.ID)
	}
	if openBox != nil {
		return fmt.Errorf("unclosed box: missing \"end\"")
	}
	if len(openFragments) > 0 {
		return fmt.Errorf("unclosed fragment: missing %d \"end\"", len(openFragments))
	}
	if len(sd.Participants) == 0 {
		return fmt.Errorf("no participants found")
	}
	return nil
}

func (sd *Diagram) parseActivationLine(action, rawName string, lineNum int, participantMap map[string]*Participant, active map[*Participant]int) error {
	name, nameOK := parseName(rawName)
	if !nameOK {
		return fmt.Errorf("line %d: invalid participant name %q", lineNum, rawName)
	}
	p := sd.getParticipant(name, participantMap)
	if strings.EqualFold(action, "activate") {
		active[p]++
		sd.Events = append(sd.Events, Event{Kind: EventActivate, Participant: p})
		return nil
	}
	if active[p] == 0 {
		return fmt.Errorf("line %d: trying to deactivate an inactive participant %q", lineNum, p.ID)
	}
	active[p]--
	sd.Events = append(sd.Events, Event{Kind: EventDeactivate, Participant: p})
	return nil
}

func (sd *Diagram) parseParticipant(line string, participants map[string]*Participant) (*Participant, bool, error) {
	match := participantRegex.FindStringSubmatch(line)
	if match == nil {
		return nil, false, nil
	}
	p, err := sd.declareParticipant(match[1], participants)
	return p, true, err
}

func nameBeforeAlias(rest string) string {
	rest = strings.TrimSpace(rest)
	if m := participantAsRegex.FindStringSubmatch(rest); m != nil {
		return m[1]
	}
	return rest
}

func (sd *Diagram) declareParticipant(rest string, participants map[string]*Participant) (*Participant, error) {
	rest = strings.TrimSpace(rest)
	id := rest
	label := ""
	if asMatch := participantAsRegex.FindStringSubmatch(rest); asMatch != nil {
		id, label = asMatch[1], asMatch[2]
	}
	id, idOK := parseName(id)
	if !idOK {
		return nil, fmt.Errorf("invalid participant name %q", id)
	}
	if label == "" {
		label = id
	}
	label = strings.Trim(label, `"`)

	if existing, exists := participants[id]; exists {
		if existing.declared {
			return nil, fmt.Errorf("duplicate participant %q", id)
		}
		existing.declared = true
		existing.Label = label
		return existing, nil
	}

	p := &Participant{
		ID:       id,
		Label:    label,
		Index:    len(sd.Participants),
		declared: true,
	}
	sd.Participants = append(sd.Participants, p)
	participants[id] = p
	return p, nil
}

func parseBoxTitle(rest string) string {
	rest = strings.TrimSpace(brTagRegex.ReplaceAllString(rest, " "))
	if loc := boxColorFuncRegex.FindStringIndex(rest); loc != nil {
		return strings.TrimSpace(rest[loc[1]:])
	}
	if loc := boxHexColorRegex.FindStringIndex(rest); loc != nil {
		return strings.TrimSpace(rest[loc[1]:])
	}
	tok := rest
	if idx := strings.IndexAny(rest, " \t"); idx >= 0 {
		tok = rest[:idx]
	}
	if cssColorNames[strings.ToLower(tok)] {
		return strings.TrimSpace(rest[len(tok):])
	}
	return rest
}

var cssColorNames = func() map[string]bool {
	const names = "aliceblue antiquewhite aqua aquamarine azure beige bisque black blanchedalmond blue " +
		"blueviolet brown burlywood cadetblue chartreuse chocolate coral cornflowerblue cornsilk crimson " +
		"cyan darkblue darkcyan darkgoldenrod darkgray darkgreen darkgrey darkkhaki darkmagenta " +
		"darkolivegreen darkorange darkorchid darkred darksalmon darkseagreen darkslateblue darkslategray " +
		"darkslategrey darkturquoise darkviolet deeppink deepskyblue dimgray dimgrey dodgerblue firebrick " +
		"floralwhite forestgreen fuchsia gainsboro ghostwhite gold goldenrod gray green greenyellow grey " +
		"honeydew hotpink indianred indigo ivory khaki lavender lavenderblush lawngreen lemonchiffon " +
		"lightblue lightcoral lightcyan lightgoldenrodyellow lightgray lightgreen lightgrey lightpink " +
		"lightsalmon lightseagreen lightskyblue lightslategray lightslategrey lightsteelblue lightyellow " +
		"lime limegreen linen magenta maroon mediumaquamarine mediumblue mediumorchid mediumpurple " +
		"mediumseagreen mediumslateblue mediumspringgreen mediumturquoise mediumvioletred midnightblue " +
		"mintcream mistyrose moccasin navajowhite navy oldlace olive olivedrab orange orangered orchid " +
		"palegoldenrod palegreen paleturquoise palevioletred papayawhip peachpuff peru pink plum " +
		"powderblue purple rebeccapurple red rosybrown royalblue saddlebrown salmon sandybrown seagreen " +
		"seashell sienna silver skyblue slateblue slategray slategrey snow springgreen steelblue tan teal " +
		"thistle tomato turquoise violet wheat white whitesmoke yellow yellowgreen transparent"
	set := map[string]bool{}
	for _, n := range strings.Fields(names) {
		set[n] = true
	}
	return set
}()

func findArrow(line string) (int, string) {
	inQuotes := false
	for i := 0; i < len(line); i++ {
		switch {
		case line[i] == '"':
			inQuotes = !inQuotes
		case !inQuotes && (line[i] == '-' || line[i] == '<'):
			for _, tok := range arrowTokens {
				if strings.HasPrefix(line[i:], tok) {
					return i, tok
				}
			}
		}
	}
	return -1, ""
}

func validName(name string) bool {
	return name != "" && !strings.ContainsAny(name, `"<>:,;(`)
}

func parseName(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if len(raw) >= 2 && strings.HasPrefix(raw, `"`) && strings.HasSuffix(raw, `"`) {
		inner := raw[1 : len(raw)-1]
		return inner, inner != "" && !strings.Contains(inner, `"`)
	}
	return raw, validName(raw)
}

func splitMessage(line string) (m messageParts, ok bool) {
	idx, arrow := findArrow(line)
	if idx < 0 {
		return m, false
	}
	m.arrow = arrow

	left := strings.TrimSpace(line[:idx])
	if !strings.HasPrefix(left, `"`) && fragmentKeywordRegex.MatchString(left) {
		return m, false
	}
	if strings.HasSuffix(left, "()") {
		m.centralFrom = true
		left = strings.TrimSpace(strings.TrimSuffix(left, "()"))
	}
	fromID, fromOK := parseName(left)
	m.fromID = fromID

	rest := strings.TrimLeft(line[idx+len(arrow):], " \t")
	if rest != "" && (rest[0] == '+' || rest[0] == '-') {
		m.activateTo = rest[0] == '+'
		m.deactivateFrom = rest[0] == '-'
		rest = rest[1:]
	}
	rest = strings.TrimSpace(rest)
	if strings.HasPrefix(rest, "()") {
		m.centralTo = true
		rest = strings.TrimSpace(strings.TrimPrefix(rest, "()"))
	}
	start := 0
	if strings.HasPrefix(rest, `"`) {
		if end := strings.Index(rest[1:], `"`); end >= 0 {
			start = end + 2
		}
	}
	colon := strings.Index(rest[start:], ":")
	if colon < 0 {
		return m, false
	}
	colon += start
	toID, toOK := parseName(rest[:colon])
	m.toID = toID
	m.label = strings.TrimSpace(rest[colon+1:])

	return m, fromOK && toOK
}

type messageParts struct {
	fromID, arrow, toID, label string
	centralFrom, centralTo     bool
	activateTo                 bool
	deactivateFrom             bool
}

func (sd *Diagram) parseMessageEvent(line string, participants map[string]*Participant, active map[*Participant]int) (bool, error) {
	parts, ok := splitMessage(line)
	if !ok {
		return false, nil
	}

	from := sd.getParticipant(parts.fromID, participants)
	to := sd.getParticipant(parts.toID, participants)

	var aType ArrowType
	switch parts.arrow {
	case "->>":
		aType = SolidArrow
	case "-->>":
		aType = DottedArrow
	case "->":
		aType = SolidOpen
	case "-->":
		aType = DottedOpen
	case "-x":
		aType = SolidCross
	case "--x":
		aType = DottedCross
	case "-)":
		aType = SolidPoint
	case "--)":
		aType = DottedPoint
	case "<<->>":
		aType = BidirectionalSolid
	case "<<-->>":
		aType = BidirectionalDotted
	}

	msgNumber := 0
	if sd.Autonumber {
		msgNumber = len(sd.Messages) + 1
	}

	msg := &Message{
		From:        from,
		To:          to,
		Label:       parts.label,
		ArrowType:   aType,
		CentralFrom: parts.centralFrom,
		CentralTo:   parts.centralTo,
		Number:      msgNumber,
	}
	sd.Messages = append(sd.Messages, msg)
	sd.Events = append(sd.Events, Event{Kind: EventMessage, Message: msg})

	if parts.activateTo {
		active[to]++
		sd.Events = append(sd.Events, Event{Kind: EventActivate, Participant: to})
	}
	if parts.deactivateFrom {
		if active[from] == 0 {
			return true, fmt.Errorf("trying to deactivate an inactive participant %q", from.ID)
		}
		active[from]--
		sd.Events = append(sd.Events, Event{Kind: EventDeactivate, Participant: from})
	}
	return true, nil
}

func (sd *Diagram) getParticipant(id string, participants map[string]*Participant) *Participant {
	if p, exists := participants[id]; exists {
		return p
	}

	p := &Participant{
		ID:    id,
		Label: id,
		Index: len(sd.Participants),
	}
	sd.Participants = append(sd.Participants, p)
	participants[id] = p
	return p
}

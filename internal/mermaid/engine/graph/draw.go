package graph

import (
	"math"
	"strings"

	"charm.land/glow/v3/internal/mermaid/engine/diagram"
	"github.com/mattn/go-runewidth"
)

const maxCanvasCells = 131072

var junctionChars = []string{
	"─", "│", "┌", "┐", "└", "┘", "├", "┤", "┬", "┴", "┼", "╴", "╵", "╶", "╷",
}

type drawing [][]string

type styleClass struct {
	name   string
	styles map[string]string
}

func (g *graph) drawNode(n *node) error {
	if n.drawingCoord == nil || n.drawing == nil {
		return nil
	}
	m, err := g.mergeDrawings(g.drawing, *n.drawingCoord, n.drawing)
	if err != nil {
		return err
	}
	g.drawing = m
	return nil
}

type textCell struct {
	text  string
	width int
}

func textCells(text string) []textCell {
	cells := make([]textCell, 0, len(text))
	var cluster strings.Builder
	clusterWidth := 0
	joinNext := false
	flush := func() {
		if cluster.Len() == 0 {
			return
		}
		value := cluster.String()
		cells = append(cells, textCell{text: value, width: runewidth.StringWidth(value)})
		cluster.Reset()
		clusterWidth = 0
	}

	for _, r := range text {
		runeWidth := runewidth.RuneWidth(r)
		if cluster.Len() > 0 && runeWidth > 0 && clusterWidth > 0 && !joinNext {
			flush()
		}
		cluster.WriteRune(r)
		if runeWidth > 0 && clusterWidth == 0 {
			clusterWidth = runeWidth
		}
		if r == '\u200d' {
			joinNext = true
		} else if runeWidth > 0 {
			joinNext = false
		}
	}
	flush()
	return cells
}

func drawTextCells(d *drawing, start drawingCoord, text string, style func(string) string) {
	textX := start.x
	lastCellX := start.x
	for _, cell := range textCells(text) {
		if cell.width == 0 {
			if lastCellX >= 0 && lastCellX < len(*d) && start.y >= 0 && start.y < len((*d)[lastCellX]) {
				(*d)[lastCellX][start.y] += style(cell.text)
			}
			continue
		}
		if textX < 0 || textX >= len(*d) || start.y < 0 || start.y >= len((*d)[textX]) {
			break
		}
		(*d)[textX][start.y] = style(cell.text)
		for offset := 1; offset < cell.width && textX+offset < len(*d); offset++ {
			(*d)[textX+offset][start.y] = ""
		}
		lastCellX = textX
		textX += cell.width
	}
}

func (d *drawing) drawText(start drawingCoord, text string) error {
	textWidth := runewidth.StringWidth(text)
	if err := d.increaseSize(start.x+textWidth, start.y); err != nil {
		return err
	}
	drawTextCells(d, start, text, func(value string) string { return value })
	return nil
}

func (g *graph) writeCell(d *drawing, x, y int, c string) {
	if d == nil || x < 0 || x >= len(*d) || y < 0 || y >= len((*d)[x]) {
		return
	}
	if c == " " {
		return
	}
	currentChar := (*d)[x][y]
	if !g.useASCII && isJunctionChar(c) && isJunctionChar(currentChar) {
		(*d)[x][y] = mergeJunctions(currentChar, c)
		return
	}
	(*d)[x][y] = c
}

func (g *graph) drawLine(d *drawing, from, to drawingCoord, offsetFrom, offsetTo int, stroke edgeStroke) ([]drawingCoord, error) {
	dir := determineDirection(genericCoord(from), genericCoord(to))
	drawnCoords := make([]drawingCoord, 0)
	maxX, maxY := maxInt(from.x, to.x)+absInt(offsetFrom)+absInt(offsetTo), maxInt(from.y, to.y)+absInt(offsetFrom)+absInt(offsetTo)
	if err := d.increaseSize(maxX, maxY); err != nil {
		return nil, err
	}

	if !g.useASCII {
		vertical := "│"
		horizontal := "─"
		switch stroke {
		case strokeThick:
			vertical = "┃"
			horizontal = "━"
		case strokeDotted:
			vertical = "┆"
			horizontal = "┄"
		case strokeSolid:
		}
		switch dir {
		case dirUp:
			for y := from.y - offsetFrom; y >= to.y-offsetTo; y-- {
				drawnCoords = append(drawnCoords, drawingCoord{from.x, y})
				g.writeCell(d, from.x, y, vertical)
			}
		case dirDown:
			for y := from.y + offsetFrom; y <= to.y+offsetTo; y++ {
				drawnCoords = append(drawnCoords, drawingCoord{from.x, y})
				g.writeCell(d, from.x, y, vertical)
			}
		case dirLeft:
			for x := from.x - offsetFrom; x >= to.x-offsetTo; x-- {
				drawnCoords = append(drawnCoords, drawingCoord{x, from.y})
				g.writeCell(d, x, from.y, horizontal)
			}
		case dirRight:
			for x := from.x + offsetFrom; x <= to.x+offsetTo; x++ {
				drawnCoords = append(drawnCoords, drawingCoord{x, from.y})
				g.writeCell(d, x, from.y, horizontal)
			}
		case dirUpperLeft:
			for x, y := from.x, from.y-offsetFrom; x >= to.x-offsetTo && y >= to.y-offsetTo; x, y = x-1, y-1 {
				drawnCoords = append(drawnCoords, drawingCoord{x, y})
				g.writeCell(d, x, y, "╲")
			}
		case dirUpperRight:
			for x, y := from.x, from.y-offsetFrom; x <= to.x+offsetTo && y >= to.y-offsetTo; x, y = x+1, y-1 {
				drawnCoords = append(drawnCoords, drawingCoord{x, y})
				g.writeCell(d, x, y, "╱")
			}
		case dirLowerLeft:
			for x, y := from.x, from.y+offsetFrom; x >= to.x-offsetTo && y <= to.y+offsetTo; x, y = x-1, y+1 {
				drawnCoords = append(drawnCoords, drawingCoord{x, y})
				g.writeCell(d, x, y, "╱")
			}
		case dirLowerRight:
			for x, y := from.x, from.y+offsetFrom; x <= to.x+offsetTo && y <= to.y+offsetTo; x, y = x+1, y+1 {
				drawnCoords = append(drawnCoords, drawingCoord{x, y})
				g.writeCell(d, x, y, "╲")
			}
		}
		return drawnCoords, nil
	}

	vertical := "|"
	horizontal := "-"
	switch stroke {
	case strokeThick:
		vertical = "I"
		horizontal = "="
	case strokeDotted:
		vertical = ":"
	case strokeSolid:
	}
	switch dir {
	case dirUp:
		for y := from.y - offsetFrom; y >= to.y-offsetTo; y-- {
			drawnCoords = append(drawnCoords, drawingCoord{from.x, y})
			g.writeCell(d, from.x, y, vertical)
		}
	case dirDown:
		for y := from.y + offsetFrom; y <= to.y+offsetTo; y++ {
			drawnCoords = append(drawnCoords, drawingCoord{from.x, y})
			g.writeCell(d, from.x, y, vertical)
		}
	case dirLeft:
		for i, x := 0, from.x-offsetFrom; x >= to.x-offsetTo; i, x = i+1, x-1 {
			drawnCoords = append(drawnCoords, drawingCoord{x, from.y})
			if stroke != strokeDotted || i%2 == 0 {
				g.writeCell(d, x, from.y, horizontal)
			}
		}
	case dirRight:
		for i, x := 0, from.x+offsetFrom; x <= to.x+offsetTo; i, x = i+1, x+1 {
			drawnCoords = append(drawnCoords, drawingCoord{x, from.y})
			if stroke != strokeDotted || i%2 == 0 {
				g.writeCell(d, x, from.y, horizontal)
			}
		}
	case dirUpperLeft:
		for x, y := from.x, from.y-offsetFrom; x >= to.x-offsetTo && y >= to.y-offsetTo; x, y = x-1, y-1 {
			drawnCoords = append(drawnCoords, drawingCoord{x, y})
			g.writeCell(d, x, y, "\\")
		}
	case dirUpperRight:
		for x, y := from.x, from.y-offsetFrom; x <= to.x+offsetTo && y >= to.y-offsetTo; x, y = x+1, y-1 {
			drawnCoords = append(drawnCoords, drawingCoord{x, y})
			g.writeCell(d, x, y, "/")
		}
	case dirLowerLeft:
		for x, y := from.x, from.y+offsetFrom; x >= to.x-offsetTo && y <= to.y+offsetTo; x, y = x-1, y+1 {
			drawnCoords = append(drawnCoords, drawingCoord{x, y})
			g.writeCell(d, x, y, "/")
		}
	case dirLowerRight:
		for x, y := from.x, from.y+offsetFrom; x <= to.x+offsetTo && y <= to.y+offsetTo; x, y = x+1, y+1 {
			drawnCoords = append(drawnCoords, drawingCoord{x, y})
			g.writeCell(d, x, y, "\\")
		}
	}
	return drawnCoords, nil
}

// Draw lays out and renders a parsed graph as text.
func Draw(properties *Properties) (string, error) {
	g, err := mkGraph(properties.data, properties.nodeSpecs)
	if err != nil {
		return "", err
	}
	g.setStyleClasses(properties)
	g.paddingX = properties.paddingX
	g.paddingY = properties.paddingY
	g.useASCII = properties.useASCII
	g.setSubgraphs(properties.subgraphs)
	if err := g.createMapping(); err != nil {
		return "", err
	}
	d, err := g.draw()
	if err != nil {
		return "", err
	}
	return drawingToString(d), nil
}

func drawBox(n *node, g graph) (*drawing, error) {
	w := 0
	for i := 0; i < 2; i++ {
		w += g.columnWidth[n.gridCoord.x+i]
	}
	h := 0
	for i := 0; i < 2; i++ {
		h += g.rowHeight[n.gridCoord.y+i]
	}

	from := drawingCoord{0, 0}
	to := drawingCoord{w, h}
	boxPtr, err := tryMkDrawing(maxInt(from.x, to.x), maxInt(from.y, to.y))
	if err != nil {
		return nil, err
	}
	boxDrawing := *boxPtr
	drawBoxBorder(&boxDrawing, from, to, g.useASCII)

	innerTop := from.y + 1
	innerHeight := h - 1
	contentTop := innerTop + (innerHeight-n.label.contentHeight())/2
	for lineIdx, line := range n.label.lines {
		textY := contentTop + lineIdx*(graphLabelLineGap+1)
		textWidth := runewidth.StringWidth(line)
		textX := from.x + w/2 - ceilDiv(textWidth, 2) + 1
		if textWidth == 0 {
			textX = from.x + 1
		}
		drawTextCells(&boxDrawing, drawingCoord{x: textX, y: textY}, line, func(value string) string {
			return value
		})
	}

	return &boxDrawing, nil
}

func drawBoxBorder(d *drawing, from, to drawingCoord, useASCII bool) {
	hChar, vChar, tl, tr, bl, br := "─", "│", "┌", "┐", "└", "┘"
	if useASCII {
		hChar, vChar, tl, tr, bl, br = "-", "|", "+", "+", "+", "+"
	}
	for x := from.x + 1; x < to.x; x++ {
		(*d)[x][from.y] = hChar
		(*d)[x][to.y] = hChar
	}
	for y := from.y + 1; y < to.y; y++ {
		(*d)[from.x][y] = vChar
		(*d)[to.x][y] = vChar
	}
	(*d)[from.x][from.y] = tl
	(*d)[to.x][from.y] = tr
	(*d)[from.x][to.y] = bl
	(*d)[to.x][to.y] = br
}

func drawSubgraph(sg *subgraph, g graph) (*drawing, error) {
	width := sg.maxX - sg.minX
	height := sg.maxY - sg.minY
	if width <= 0 || height <= 0 {
		return tryMkDrawing(0, 0)
	}
	from := drawingCoord{0, 0}
	to := drawingCoord{width, height}
	sgPtr, err := tryMkDrawing(width, height)
	if err != nil {
		return nil, err
	}
	drawBoxBorder(sgPtr, from, to, g.useASCII)
	return sgPtr, nil
}

func drawSubgraphLabel(sg *subgraph) (*drawing, drawingCoord, error) {
	width := sg.maxX - sg.minX
	height := sg.maxY - sg.minY
	if width <= 0 || height <= 0 {
		d, err := tryMkDrawing(0, 0)
		return d, drawingCoord{0, 0}, err
	}
	from := drawingCoord{0, 0}
	to := drawingCoord{width, height}
	labelPtr, err := tryMkDrawing(width, height)
	if err != nil {
		return nil, drawingCoord{}, err
	}
	labelDrawing := *labelPtr
	for lineIdx, line := range sg.label.lines {
		labelY := from.y + 1 + lineIdx*(graphLabelLineGap+1)
		labelX := from.x + width/2 - runewidth.StringWidth(line)/2
		if labelX < from.x+1 {
			labelX = from.x + 1
		}
		if runewidth.StringWidth(line) == 0 && labelX >= to.x {
			labelX = to.x - 1
		}
		drawTextCells(&labelDrawing, drawingCoord{x: labelX, y: labelY}, line, func(value string) string {
			return value
		})
	}
	return &labelDrawing, drawingCoord{sg.minX, sg.minY}, nil
}

func (d *drawing) increaseSize(x, y int) error {
	currSizeX, currSizeY := getDrawingSize(d)
	targetX := maxInt(x, currSizeX)
	targetY := maxInt(y, currSizeY)
	if targetX == currSizeX && targetY == currSizeY {
		return nil
	}
	drawingWithNewSize, err := tryMkDrawing(targetX, targetY)
	if err != nil {
		return err
	}
	for ix := 0; ix < len(*drawingWithNewSize); ix++ {
		for iy := 0; iy < len((*drawingWithNewSize)[0]); iy++ {
			if ix < len(*d) && iy < len((*d)[0]) {
				(*drawingWithNewSize)[ix][iy] = (*d)[ix][iy]
			}
		}
	}
	*d = *drawingWithNewSize
	return nil
}

func (g *graph) setDrawingSizeToGridConstraints() error {
	maxX := 0
	maxY := 0
	for _, w := range g.columnWidth {
		maxX += w
	}
	for _, h := range g.rowHeight {
		maxY += h
	}
	if maxX <= 0 || maxY <= 0 {
		return nil
	}
	return g.drawing.increaseSize(maxX-1, maxY-1)
}

var junctionMap = map[string]map[string]string{
	"─": {"│": "┼", "┌": "┬", "┐": "┬", "└": "┴", "┘": "┴", "├": "┼", "┤": "┼", "┬": "┬", "┴": "┴"},
	"│": {"─": "┼", "┌": "├", "┐": "┤", "└": "├", "┘": "┤", "├": "├", "┤": "┤", "┬": "┼", "┴": "┼"},
	"┌": {"─": "┬", "│": "├", "┐": "┬", "└": "├", "┘": "┼", "├": "├", "┤": "┼", "┬": "┬", "┴": "┼"},
	"┐": {"─": "┬", "│": "┤", "┌": "┬", "└": "┼", "┘": "┤", "├": "┼", "┤": "┤", "┬": "┬", "┴": "┼"},
	"└": {"─": "┴", "│": "├", "┌": "├", "┐": "┼", "┘": "┴", "├": "├", "┤": "┼", "┬": "┼", "┴": "┴"},
	"┘": {"─": "┴", "│": "┤", "┌": "┼", "┐": "┤", "└": "┴", "├": "┼", "┤": "┤", "┬": "┼", "┴": "┴"},
	"├": {"─": "┼", "│": "├", "┌": "├", "┐": "┼", "└": "├", "┘": "┼", "┤": "┼", "┬": "┼", "┴": "┼"},
	"┤": {"─": "┼", "│": "┤", "┌": "┼", "┐": "┤", "└": "┼", "┘": "┤", "├": "┼", "┬": "┼", "┴": "┼"},
	"┬": {"─": "┬", "│": "┼", "┌": "┬", "┐": "┬", "└": "┼", "┘": "┼", "├": "┼", "┤": "┼", "┴": "┼"},
	"┴": {"─": "┴", "│": "┼", "┌": "┼", "┐": "┼", "└": "┴", "┘": "┴", "├": "┼", "┤": "┼", "┬": "┼"},
}

func mergeJunctions(c1, c2 string) string {
	if merged, ok := junctionMap[c1][c2]; ok {
		return merged
	}
	return c1
}

func (g *graph) mergeDrawings(baseDrawing *drawing, mergeCoord drawingCoord, drawings ...*drawing) (*drawing, error) {
	maxX, maxY := getDrawingSize(baseDrawing)
	for _, d := range drawings {
		if d == nil {
			continue
		}
		dX, dY := getDrawingSize(d)
		if dX >= 0 {
			maxX = maxInt(maxX, dX+mergeCoord.x)
		}
		if dY >= 0 {
			maxY = maxInt(maxY, dY+mergeCoord.y)
		}
	}

	if err := baseDrawing.increaseSize(maxX, maxY); err != nil {
		return nil, err
	}

	for _, d := range drawings {
		if d == nil {
			continue
		}
		for x := 0; x < len(*d); x++ {
			for y := 0; y < len((*d)[0]); y++ {
				c := (*d)[x][y]
				if c != " " {
					tx, ty := x+mergeCoord.x, y+mergeCoord.y
					if tx < 0 || tx >= len(*baseDrawing) || ty < 0 || ty >= len((*baseDrawing)[0]) {
						continue
					}
					currentChar := (*baseDrawing)[tx][ty]
					if !g.useASCII && isJunctionChar(c) && isJunctionChar(currentChar) {
						(*baseDrawing)[tx][ty] = mergeJunctions(currentChar, c)
					} else {
						(*baseDrawing)[tx][ty] = c
					}
				}
			}
		}
	}

	return baseDrawing, nil
}

func isJunctionChar(c string) bool {
	for _, junctionChar := range junctionChars {
		if c == junctionChar {
			return true
		}
	}
	return false
}

func drawingToString(d *drawing) string {
	maxX, maxY := getDrawingSize(d)
	var dBuilder strings.Builder
	if len(*d) > 0 {
		dBuilder.Grow(len(*d) * len((*d)[0]))
	}
	for y := 0; y <= maxY; y++ {
		for x := 0; x <= maxX; x++ {
			dBuilder.WriteString((*d)[x][y])
		}
		if y != maxY {
			dBuilder.WriteString("\n")
		}
	}
	return dBuilder.String()
}

func tryMkDrawing(x, y int) (*drawing, error) {
	if x < 0 || y < 0 || x >= math.MaxInt || y >= math.MaxInt {
		return nil, diagram.ErrQuotaExceeded
	}
	w := x + 1
	h := y + 1
	if w > maxCanvasCells/h {
		return nil, diagram.ErrQuotaExceeded
	}
	d := make(drawing, w)
	cells := make([]string, w*h)
	for i := range cells {
		cells[i] = " "
	}
	for i := 0; i < w; i++ {
		start := i * h
		end := start + h
		d[i] = cells[start:end:end]
	}
	return &d, nil
}

func copyCanvas(toBeCopied *drawing) (*drawing, error) {
	x, y := getDrawingSize(toBeCopied)
	return tryMkDrawing(x, y)
}

func getDrawingSize(d *drawing) (int, int) {
	if d == nil || len(*d) == 0 {
		return -1, -1
	}
	return len(*d) - 1, len((*d)[0]) - 1
}

func determineDirection(from, to genericCoord) direction {
	if from.x == to.x {
		if from.y < to.y {
			return dirDown
		}
		return dirUp
	}
	if from.y == to.y {
		if from.x < to.x {
			return dirRight
		}
		return dirLeft
	}
	if from.x < to.x {
		if from.y < to.y {
			return dirLowerRight
		}
		return dirUpperRight
	}
	if from.y < to.y {
		return dirLowerLeft
	}
	return dirUpperLeft
}

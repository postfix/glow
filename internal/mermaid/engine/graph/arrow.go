package graph

import (
	"container/heap"
	"fmt"
	"slices"

	"charm.land/glow/v3/internal/mermaid/engine/diagram"
)

const (
	maxAStarSteps      = 15000
	maxTotalAStarSteps = 40000
)

type priorityQueueItem struct {
	coord    gridCoord
	priority int
	index    int
}

type priorityQueue []*priorityQueueItem

func (pq priorityQueue) Len() int { return len(pq) }

func (pq priorityQueue) Less(i, j int) bool {
	return pq[i].priority < pq[j].priority
}

func (pq priorityQueue) Swap(i, j int) {
	pq[i], pq[j] = pq[j], pq[i]
	pq[i].index = i
	pq[j].index = j
}

func (pq *priorityQueue) Push(x any) {
	n := len(*pq)
	item := x.(*priorityQueueItem)
	item.index = n
	*pq = append(*pq, item)
}

func (pq *priorityQueue) Pop() any {
	old := *pq
	n := len(old)
	item := old[n-1]
	old[n-1] = nil
	item.index = -1
	*pq = old[0 : n-1]
	return item
}

func heuristic(a, b gridCoord) int {
	absX := absInt(a.x - b.x)
	absY := absInt(a.y - b.y)
	if absX == 0 || absY == 0 {
		return absX + absY
	}
	return absX + absY + 1
}

var cardinalDirections = [4]gridCoord{{1, 0}, {-1, 0}, {0, 1}, {0, -1}}

func (g *graph) getPath(from, to gridCoord) ([]gridCoord, error) {
	pq := &priorityQueue{}
	heap.Init(pq)
	heap.Push(pq, &priorityQueueItem{coord: from, priority: 0})

	costSoFar := map[gridCoord]int{from: 0}
	cameFrom := map[gridCoord]gridCoord{}

	steps := 0
	for pq.Len() > 0 {
		steps++
		g.astarSteps++
		if steps > maxAStarSteps || g.astarSteps > maxTotalAStarSteps {
			return nil, diagram.ErrQuotaExceeded
		}
		current := heap.Pop(pq).(*priorityQueueItem).coord

		if current.equals(to) {
			path := []gridCoord{current}
			for {
				prev, ok := cameFrom[current]
				if !ok {
					break
				}
				path = append(path, prev)
				current = prev
			}
			slices.Reverse(path)
			return path, nil
		}

		for _, dir := range cardinalDirections {
			next := gridCoord{x: current.x + dir.x, y: current.y + dir.y}
			if !g.isFreeInGrid(next) && !next.equals(to) {
				continue
			}

			newCost := costSoFar[current] + 1
			if cost, ok := costSoFar[next]; !ok || newCost < cost {
				costSoFar[next] = newCost
				priority := newCost + heuristic(next, to)
				heap.Push(pq, &priorityQueueItem{coord: next, priority: priority})
				cameFrom[next] = current
			}
		}
	}

	return nil, fmt.Errorf("no path found")
}

func (g *graph) isFreeInGrid(c gridCoord) bool {
	if c.x < 0 || c.y < 0 {
		return false
	}
	return g.grid[c] == nil
}

func (g *graph) drawEdgeIntoLayers(e *edge, lineLayer, boxStartLayer, arrowHeadLayer, cornerLayer, labelLayer *drawing) error {
	if len(e.path) < 2 {
		return nil
	}
	if err := g.drawArrowLabelInto(labelLayer, e); err != nil {
		return err
	}
	linesDrawn, lineDirs, err := g.drawPathInto(lineLayer, e)
	if err != nil {
		return err
	}
	if len(linesDrawn) == 0 {
		return nil
	}
	g.drawBoxStartInto(boxStartLayer, e.path, linesDrawn[0], e.stroke)
	skipHead := e.head == headNone
	if skipHead {
		g.drawBoxEndInto(boxStartLayer, linesDrawn[len(linesDrawn)-1], lineDirs[len(lineDirs)-1], e.stroke)
	} else {
		g.drawArrowHeadInto(arrowHeadLayer, linesDrawn[len(linesDrawn)-1], lineDirs[len(lineDirs)-1], e.head)
	}
	if e.isBidirectional && !skipHead {
		g.drawArrowHeadInto(arrowHeadLayer, reverseDrawingLine(linesDrawn[0]), lineDirs[0].getOpposite(), e.head)
	}
	g.drawCornersInto(cornerLayer, e)
	return nil
}

func reverseDrawingLine(line []drawingCoord) []drawingCoord {
	if len(line) == 0 {
		return line
	}
	reversed := make([]drawingCoord, len(line))
	for i, coord := range line {
		reversed[len(line)-1-i] = coord
	}
	return reversed
}

func mergePath(path []gridCoord) []gridCoord {
	if len(path) <= 2 {
		return path
	}
	indexToRemove := []int{}
	step0 := path[0]
	step1 := path[1]
	for idx, step2 := range path[2:] {
		prevDir := determineDirection(genericCoord(step0), genericCoord(step1))
		dir := determineDirection(genericCoord(step1), genericCoord(step2))
		if prevDir == dir {
			indexToRemove = append(indexToRemove, idx+1)
		}
		step0 = step1
		step1 = step2
	}
	newPath := make([]gridCoord, 0, len(path)-len(indexToRemove))
	for idx, step := range path {
		if !slices.Contains(indexToRemove, idx) {
			newPath = append(newPath, step)
		}
	}
	return newPath
}

func (g *graph) drawPathInto(d *drawing, e *edge) ([][]drawingCoord, []direction, error) {
	path, stroke := e.path, e.stroke
	previousCoord := path[0]
	linesDrawn := make([][]drawingCoord, 0)
	lineDirs := make([]direction, 0)
	for _, nextCoord := range path[1:] {
		previousDrawingCoord := g.edgeDrawingCoord(e, previousCoord)
		nextDrawingCoord := g.edgeDrawingCoord(e, nextCoord)
		if previousDrawingCoord.equals(nextDrawingCoord) {
			continue
		}
		dir := determineDirection(genericCoord(previousCoord), genericCoord(nextCoord))
		s, err := g.drawLine(d, previousDrawingCoord, nextDrawingCoord, 1, -1, stroke)
		if err != nil {
			return nil, nil, err
		}
		if len(s) == 0 {
			s = append(s, previousDrawingCoord)
		}
		linesDrawn = append(linesDrawn, s)
		lineDirs = append(lineDirs, dir)
		previousCoord = nextCoord
	}
	return linesDrawn, lineDirs, nil
}

func (g *graph) drawBoxStartInto(d *drawing, path []gridCoord, firstLine []drawingCoord, stroke edgeStroke) {
	if g.useASCII || stroke == strokeThick || len(firstLine) == 0 || len(path) < 2 {
		return
	}
	from := firstLine[0]
	dir := determineDirection(genericCoord(path[0]), genericCoord(path[1]))
	switch dir {
	case dirUp:
		g.writeCell(d, from.x, from.y+1, "┴")
	case dirDown:
		g.writeCell(d, from.x, from.y-1, "┬")
	case dirLeft:
		g.writeCell(d, from.x+1, from.y, "┤")
	case dirRight:
		g.writeCell(d, from.x-1, from.y, "├")
	}
}

func (g *graph) drawBoxEndInto(d *drawing, lastLine []drawingCoord, dir direction, stroke edgeStroke) {
	if g.useASCII || stroke == strokeThick || len(lastLine) == 0 {
		return
	}
	to := lastLine[len(lastLine)-1]
	switch dir {
	case dirUp:
		g.writeCell(d, to.x, to.y-1, "┬")
	case dirDown:
		g.writeCell(d, to.x, to.y+1, "┴")
	case dirLeft:
		g.writeCell(d, to.x-1, to.y, "├")
	case dirRight:
		g.writeCell(d, to.x+1, to.y, "┤")
	}
}

func (g *graph) drawArrowHeadInto(d *drawing, line []drawingCoord, fallback direction, head edgeHead) {
	if len(line) == 0 {
		return
	}
	from := line[0]
	lastPos := line[len(line)-1]
	dir := determineDirection(genericCoord(from), genericCoord(lastPos))
	if len(line) == 1 || dir == dirMiddle {
		dir = fallback
	}

	if head == headCircle || head == headCross {
		g.writeCell(d, lastPos.x, lastPos.y, specialArrowHead(head, g.useASCII))
		return
	}

	g.writeCell(d, lastPos.x, lastPos.y, directionalArrowHead(dir, fallback, g.useASCII))
}

func directionalArrowHead(dir, fallback direction, useASCII bool) string {
	if useASCII {
		if char := asciiArrowHead(dir); char != "" {
			return char
		}
		if char := asciiArrowHead(fallback); char != "" {
			return char
		}
		return "*"
	}
	if char := unicodeArrowHead(dir); char != "" {
		return char
	}
	if char := unicodeArrowHead(fallback); char != "" {
		return char
	}
	return "●"
}

func specialArrowHead(head edgeHead, useASCII bool) string {
	if useASCII {
		if head == headCross {
			return "x"
		}
		return "o"
	}
	if head == headCross {
		return "✕"
	}
	return "●"
}

func unicodeArrowHead(dir direction) string {
	switch dir {
	case dirUp:
		return "▲"
	case dirDown:
		return "▼"
	case dirLeft:
		return "◄"
	case dirRight:
		return "►"
	case dirUpperRight:
		return "◥"
	case dirUpperLeft:
		return "◤"
	case dirLowerRight:
		return "◢"
	case dirLowerLeft:
		return "◣"
	default:
		return ""
	}
}

func asciiArrowHead(dir direction) string {
	switch dir {
	case dirUp:
		return "^"
	case dirDown:
		return "v"
	case dirLeft:
		return "<"
	case dirRight:
		return ">"
	default:
		return ""
	}
}

func (g *graph) drawCornersInto(d *drawing, e *edge) {
	path, stroke := e.path, e.stroke
	thick := !g.useASCII && stroke == strokeThick
	for idx, coord := range path {
		if idx == 0 || idx == len(path)-1 {
			continue
		}
		dc := g.edgeDrawingCoord(e, coord)
		prevDir := determineDirection(genericCoord(path[idx-1]), genericCoord(coord))
		nextDir := determineDirection(genericCoord(coord), genericCoord(path[idx+1]))
		g.writeCell(d, dc.x, dc.y, cornerGlyph(prevDir, nextDir, g.useASCII, thick))
	}
}

func cornerGlyph(prevDir, nextDir direction, useASCII, thick bool) string {
	if useASCII {
		return "+"
	}
	switch {
	case (prevDir == dirRight && nextDir == dirDown) || (prevDir == dirUp && nextDir == dirLeft):
		if thick {
			return "┓"
		}
		return "┐"
	case (prevDir == dirRight && nextDir == dirUp) || (prevDir == dirDown && nextDir == dirLeft):
		if thick {
			return "┛"
		}
		return "┘"
	case (prevDir == dirLeft && nextDir == dirDown) || (prevDir == dirUp && nextDir == dirRight):
		if thick {
			return "┏"
		}
		return "┌"
	case (prevDir == dirLeft && nextDir == dirUp) || (prevDir == dirDown && nextDir == dirRight):
		if thick {
			return "┗"
		}
		return "└"
	default:
		return "+"
	}
}

func (g *graph) drawArrowLabelInto(d *drawing, e *edge) error {
	if len(e.text) == 0 {
		return nil
	}
	if e.fanout {
		x, _, y := g.fanoutLabelBounds(e)
		return d.drawText(drawingCoord{x: x, y: y}, e.text)
	}
	if len(e.labelLine) < 2 {
		return nil
	}
	line := g.lineToDrawing(e.labelLine)
	if e.isBidirectional {
		line = insetLine(line, 2)
	} else {
		line = insetLine(line, 1)
	}
	return d.drawTextOnLine(line, e.text)
}

func insetLine(line []drawingCoord, insetStart int) []drawingCoord {
	if len(line) < 2 {
		return line
	}
	const endInset = 1
	dir := determineDirection(genericCoord(line[0]), genericCoord(line[1]))
	a, b := line[0], line[1]
	switch dir {
	case dirRight:
		a.x += insetStart
		b.x -= endInset
	case dirLeft:
		a.x -= insetStart
		b.x += endInset
	case dirDown:
		a.y += insetStart
		b.y -= endInset
	case dirUp:
		a.y -= insetStart
		b.y += endInset
	default:
		return line
	}
	return []drawingCoord{a, b}
}

func (d *drawing) drawTextOnLine(line []drawingCoord, label string) error {
	var minX, maxX, minY, maxY int
	if line[0].x > line[1].x {
		minX, maxX = line[1].x, line[0].x
	} else {
		minX, maxX = line[0].x, line[1].x
	}
	if line[0].y > line[1].y {
		minY, maxY = line[1].y, line[0].y
	} else {
		minY, maxY = line[0].y, line[1].y
	}
	middleX := minX + (maxX-minX)/2
	middleY := minY + (maxY-minY)/2
	startLabelCoord := drawingCoord{x: middleX - len(label)/2, y: middleY}
	return d.drawText(startLabelCoord, label)
}

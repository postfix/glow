package graph

import (
	"errors"

	"charm.land/glow/v3/internal/mermaid/engine/diagram"
)

type edgeStroke int

const (
	strokeSolid edgeStroke = iota
	strokeDotted
	strokeThick
)

type edgeHead int

const (
	headArrow edgeHead = iota
	headCircle
	headCross
	headNone
)

type edge struct {
	from            *node
	to              *node
	text            string
	isBidirectional bool
	stroke          edgeStroke
	head            edgeHead
	path            []gridCoord
	labelLine       []gridCoord
	fanout          bool
	startDir        direction
	endDir          direction
}

func (g *graph) determinePath(e *edge) error {
	key := newEdgePair(e.from.index, e.to.index)
	duplicateIndex := g.edgeCounts[key]

	if startDir, endDir, ok := g.parallelDirections(e, duplicateIndex); ok {
		from := e.from.gridCoord.direction(startDir)
		to := e.to.gridCoord.direction(endDir)
		path, err := g.getPath(from, to)
		if err == nil {
			e.startDir = startDir
			e.endDir = endDir
			e.path = mergePath(path)
			g.edgeCounts[key]++
			return nil
		}
		if errors.Is(err, diagram.ErrQuotaExceeded) {
			return err
		}
	}

	preferredDir, preferredOppositeDir, alternativeDir, alternativeOppositeDir := g.determineStartAndEndDir(e)

	from := e.from.gridCoord.direction(preferredDir)
	to := e.to.gridCoord.direction(preferredOppositeDir)

	preferredPath, err := g.getPath(from, to)
	if err != nil {
		if errors.Is(err, diagram.ErrQuotaExceeded) {
			return err
		}
		e.startDir = alternativeDir
		e.endDir = alternativeOppositeDir
		return nil
	}
	preferredPath = mergePath(preferredPath)

	from = e.from.gridCoord.direction(alternativeDir)
	to = e.to.gridCoord.direction(alternativeOppositeDir)

	alternativePath, err := g.getPath(from, to)
	if err != nil {
		if errors.Is(err, diagram.ErrQuotaExceeded) {
			return err
		}
		e.startDir = preferredDir
		e.endDir = preferredOppositeDir
		e.path = preferredPath
		g.edgeCounts[key]++
		return nil
	}
	alternativePath = mergePath(alternativePath)

	if len(preferredPath) <= len(alternativePath) {
		e.startDir = preferredDir
		e.endDir = preferredOppositeDir
		e.path = preferredPath
	} else {
		e.startDir = alternativeDir
		e.endDir = alternativeOppositeDir
		e.path = alternativePath
	}
	g.edgeCounts[key]++
	return nil
}

func (g *graph) parallelDirections(e *edge, duplicateIndex int) (direction, direction, bool) {
	if duplicateIndex == 0 {
		return dirMiddle, dirMiddle, false
	}

	dir := determineDirection(genericCoord(*e.from.gridCoord), genericCoord(*e.to.gridCoord))
	switch {
	case g.graphDirection == dirLR && (dir == dirRight || dir == dirLeft):
		options := [][2]direction{{dirDown, dirDown}, {dirUp, dirUp}}
		if duplicateIndex-1 < len(options) {
			return options[duplicateIndex-1][0], options[duplicateIndex-1][1], true
		}
	case g.graphDirection == dirTD && (dir == dirDown || dir == dirUp):
		options := [][2]direction{{dirRight, dirRight}, {dirLeft, dirLeft}}
		if duplicateIndex-1 < len(options) {
			return options[duplicateIndex-1][0], options[duplicateIndex-1][1], true
		}
	}

	return dirMiddle, dirMiddle, false
}

const maxLabelCheckSteps = 20000

func (g *graph) countLabelCheck() error {
	g.labelCheckSteps++
	if g.labelCheckSteps > maxLabelCheckSteps {
		return diagram.ErrQuotaExceeded
	}
	return nil
}

func (g *graph) determineLabelLine(e *edge) error {
	lenLabel := len(e.text)
	if lenLabel == 0 || len(e.path) < 2 {
		return nil
	}
	prevStep := e.path[0]
	var largestLine []gridCoord
	var largestLineSize int
	var fallbackLine []gridCoord
	var fallbackLineSize int
	for _, step := range e.path[1:] {
		line := []gridCoord{prevStep, step}
		prevStep = step
		lineWidth := g.calculateLineWidth(line)
		if g.isNodeColumn(labelMiddleX(line)) {
			okBounds, err := g.labelBoundsAvailable(e, line)
			if err != nil {
				return err
			}
			if okBounds && lineWidth > fallbackLineSize {
				fallbackLineSize = lineWidth
				fallbackLine = line
			}
			continue
		}
		okLine, err := g.labelLineAvailable(e, line)
		if err != nil {
			return err
		}
		if !okLine {
			continue
		}
		okBounds, err := g.labelBoundsAvailable(e, line)
		if err != nil {
			return err
		}
		if !okBounds {
			continue
		}
		if lineWidth >= lenLabel {
			largestLine = line
			break
		}
		if lineWidth > largestLineSize {
			largestLineSize = lineWidth
			largestLine = line
		}
	}
	if largestLine == nil {
		subsegs, err := g.unusedLabelSubsegments(e)
		if err != nil {
			return err
		}
		for _, line := range subsegs {
			lineWidth := g.calculateLineWidth(line)
			if lineWidth >= lenLabel {
				largestLine = line
				break
			}
			if lineWidth > largestLineSize {
				largestLineSize = lineWidth
				largestLine = line
			}
		}
	}
	if largestLine == nil {
		largestLine = fallbackLine
	}
	if largestLine == nil {
		largestLine = []gridCoord{e.path[0], e.path[1]}
	}

	middleX := labelMiddleX(largestLine)
	labelPadding := labelPaddingForEdge(e)
	g.columnWidth[middleX] = maxInt(g.columnWidth[middleX], lenLabel+labelPadding)
	g.invalidateCoordCache()
	if err := g.ensureLabelLineClear(e, largestLine); err != nil {
		return err
	}
	e.labelLine = largestLine
	return nil
}

func labelMiddleX(line []gridCoord) int {
	minX, maxX := line[0].x, line[1].x
	if minX > maxX {
		minX, maxX = maxX, minX
	}
	return minX + (maxX-minX)/2
}

func (g *graph) labelLineAvailable(e *edge, line []gridCoord) (bool, error) {
	for _, other := range g.edges {
		if err := g.countLabelCheck(); err != nil {
			return false, err
		}
		if other == e || len(other.labelLine) == 0 {
			continue
		}
		if labelsOverlap(g, e, line, other) {
			return false, nil
		}
	}
	return true, nil
}

func labelPaddingForEdge(e *edge) int {
	if e.isBidirectional {
		return 4
	}
	return 3
}

func (g *graph) labelBoundsAvailable(e *edge, line []gridCoord) (bool, error) {
	drawingLine := g.lineToDrawing(line)
	if e.isBidirectional {
		drawingLine = insetLine(drawingLine, 2)
	} else {
		drawingLine = insetLine(drawingLine, 1)
	}
	start, end, y := labelBounds(drawingLine, e.text)
	for _, other := range g.edges {
		if err := g.countLabelCheck(); err != nil {
			return false, err
		}
		if len(other.path) < 2 || other.head == headNone {
			continue
		}
		arrow := g.arrowheadPosition(other)
		if arrow.y == y && rangesOverlap(start, end, arrow.x, arrow.x) {
			return false, nil
		}
		if other.isBidirectional {
			arrow = g.arrowheadPositionFromStart(other)
			if arrow.y == y && rangesOverlap(start, end, arrow.x, arrow.x) {
				return false, nil
			}
		}
	}
	for _, n := range g.nodes {
		if err := g.countLabelCheck(); err != nil {
			return false, err
		}
		if g.labelOverlapsNodeBorder(n, start, end, y) {
			return false, nil
		}
	}
	return true, nil
}

func (g *graph) arrowheadPosition(e *edge) drawingCoord {
	last := g.gridToDrawingCoord(e.path[len(e.path)-1])
	if len(e.path) < 2 {
		return last
	}
	previous := g.gridToDrawingCoord(e.path[len(e.path)-2])
	dir := determineDirection(genericCoord(previous), genericCoord(last))
	dx, dy := drawingStep(dir)
	return drawingCoord{x: last.x - dx, y: last.y - dy}
}

func (g *graph) arrowheadPositionFromStart(e *edge) drawingCoord {
	first := g.gridToDrawingCoord(e.path[0])
	if len(e.path) < 2 {
		return first
	}
	next := g.gridToDrawingCoord(e.path[1])
	dir := determineDirection(genericCoord(next), genericCoord(first))
	dx, dy := drawingStep(dir)
	return drawingCoord{x: first.x - dx, y: first.y - dy}
}

func drawingStep(dir direction) (int, int) {
	switch dir {
	case dirUp:
		return 0, -1
	case dirDown:
		return 0, 1
	case dirLeft:
		return -1, 0
	case dirRight:
		return 1, 0
	}
	return 0, 0
}

func (g *graph) labelOverlapsNodeBorder(n *node, start, end, y int) bool {
	if n.gridCoord == nil {
		return false
	}
	from := g.gridToDrawingCoord(*n.gridCoord)
	to := drawingCoord{
		x: from.x + g.columnWidth[n.gridCoord.x] + g.columnWidth[n.gridCoord.x+1],
		y: from.y + g.rowHeight[n.gridCoord.y] + g.rowHeight[n.gridCoord.y+1],
	}
	if y != from.y && y != to.y {
		return false
	}
	return rangesOverlap(start, end, from.x, to.x)
}

func (g *graph) ensureLabelLineClear(e *edge, line []gridCoord) error {
	for attempt := 0; attempt < 8; attempt++ {
		ok, err := g.labelBoundsAvailable(e, line)
		if err != nil {
			return err
		}
		if ok {
			return nil
		}
		dir := determineDirection(genericCoord(line[0]), genericCoord(line[1]))
		switch dir {
		case dirDown:
			g.rowHeight[line[0].y+1] += 2
		case dirUp:
			g.rowHeight[line[0].y-1] += 2
		case dirRight:
			g.columnWidth[line[0].x+1] += 2
		case dirLeft:
			g.columnWidth[line[0].x-1] += 2
		default:
			return nil
		}
		g.invalidateCoordCache()
	}
	return nil
}

func labelsOverlap(g *graph, firstEdge *edge, firstLine []gridCoord, secondEdge *edge) bool {
	firstDrawingLine := g.lineToDrawing(firstLine)
	secondDrawingLine := g.lineToDrawing(secondEdge.labelLine)
	if firstEdge.isBidirectional {
		firstDrawingLine = insetLine(firstDrawingLine, 2)
	} else {
		firstDrawingLine = insetLine(firstDrawingLine, 1)
	}
	if secondEdge.isBidirectional {
		secondDrawingLine = insetLine(secondDrawingLine, 2)
	} else {
		secondDrawingLine = insetLine(secondDrawingLine, 1)
	}
	firstStart, firstEnd, firstY := labelBounds(firstDrawingLine, firstEdge.text)
	secondStart, secondEnd, secondY := labelBounds(secondDrawingLine, secondEdge.text)
	return firstY == secondY && rangesOverlap(firstStart, firstEnd, secondStart, secondEnd)
}

func labelBounds(line []drawingCoord, label string) (int, int, int) {
	middleX := line[0].x + (line[1].x-line[0].x)/2
	middleY := line[0].y + (line[1].y-line[0].y)/2
	start := middleX - len(label)/2
	return start, start + len(label) - 1, middleY
}

func rangesOverlap(firstStart, firstEnd, secondStart, secondEnd int) bool {
	firstMin, firstMax := firstStart, firstEnd
	if firstMin > firstMax {
		firstMin, firstMax = firstMax, firstMin
	}
	secondMin, secondMax := secondStart, secondEnd
	if secondMin > secondMax {
		secondMin, secondMax = secondMax, secondMin
	}
	return firstMin <= secondMax && secondMin <= firstMax
}

func (g *graph) unusedLabelSubsegments(e *edge) ([][]gridCoord, error) {
	var segments [][]gridCoord
	for i, start := range e.path[:len(e.path)-1] {
		end := e.path[i+1]
		if start.y != end.y || start.x == end.x {
			continue
		}
		minX, maxX := start.x, end.x
		if minX > maxX {
			minX, maxX = maxX, minX
		}
		for middleX := minX + 1; middleX < maxX; middleX++ {
			if g.isNodeColumn(middleX) {
				continue
			}
			line := []gridCoord{{x: middleX - 1, y: start.y}, {x: middleX + 1, y: start.y}}
			okLine, err := g.labelLineAvailable(e, line)
			if err != nil {
				return nil, err
			}
			if okLine {
				okBounds, err := g.labelBoundsAvailable(e, line)
				if err != nil {
					return nil, err
				}
				if okBounds {
					segments = append(segments, line)
				}
			}
		}
	}
	return segments, nil
}

func (g *graph) isNodeColumn(x int) bool {
	for _, n := range g.nodes {
		if n.gridCoord == nil {
			continue
		}
		if x >= n.gridCoord.x && x <= n.gridCoord.x+2 {
			return true
		}
	}
	return false
}

func (g graph) calculateLineWidth(line []gridCoord) int {
	totalSize := 0
	for _, c := range line {
		totalSize += g.columnWidth[c.x]
	}
	return totalSize
}

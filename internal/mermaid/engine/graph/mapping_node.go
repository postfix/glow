package graph

import "charm.land/glow/v3/internal/mermaid/engine/diagram"

const maxGridProbeSteps = 1000

type node struct {
	name           string
	label          graphLabel
	drawing        *drawing
	drawingCoord   *drawingCoord
	gridCoord      *gridCoord
	drawn          bool
	index          int
	styleClassName string
	styleClass     styleClass
}

func (n node) String() string {
	return n.name
}

func (n *node) setCoord(c *drawingCoord) {
	n.drawingCoord = c
}

func (n *node) setDrawing(g graph) (*drawing, error) {
	d, err := drawBox(n, g)
	if err != nil {
		return nil, err
	}
	n.drawing = d
	return d, nil
}

func (g *graph) setColumnWidth(n *node) {
	col1 := 1
	col2 := 2*g.boxBorderPadding + n.label.width
	col3 := 1
	colsToBePlaced := []int{col1, col2, col3}
	rowsToBePlaced := []int{1, n.label.contentHeight() + 2*g.boxBorderPadding, 1}

	for idx, col := range colsToBePlaced {
		xCoord := n.gridCoord.x + idx
		g.columnWidth[xCoord] = maxInt(g.columnWidth[xCoord], col)
	}

	for idx, row := range rowsToBePlaced {
		yCoord := n.gridCoord.y + idx
		g.rowHeight[yCoord] = maxInt(g.rowHeight[yCoord], row)
	}

	if n.gridCoord.x > 0 {
		g.columnWidth[n.gridCoord.x-1] = g.paddingX
	}
	if n.gridCoord.y > 0 {
		basePadding := g.paddingY
		if g.hasIncomingEdgeFromOutsideSubgraph(n) {
			const subgraphOverhead = 4
			basePadding += subgraphOverhead
		}
		g.rowHeight[n.gridCoord.y-1] = maxInt(g.rowHeight[n.gridCoord.y-1], basePadding)
	}
	g.invalidateCoordCache()
}

func (g *graph) increaseGridSizeForPath(path []gridCoord) {
	for _, c := range path {
		if _, exists := g.columnWidth[c.x]; !exists {
			g.columnWidth[c.x] = g.paddingX / 2
		}
		if _, exists := g.rowHeight[c.y]; !exists {
			g.rowHeight[c.y] = g.paddingY / 2
		}
	}
	g.invalidateCoordCache()
}

func (g *graph) reserveSpotInGrid(n *node, requestedCoord *gridCoord) (*gridCoord, error) {
	curr := *requestedCoord
	for step := 0; g.grid[curr] != nil; step++ {
		if step >= maxGridProbeSteps {
			return nil, diagram.ErrQuotaExceeded
		}
		if g.graphDirection == dirLR {
			curr.y += 4
		} else {
			curr.x += 4
		}
	}
	for x := 0; x < 3; x++ {
		for y := 0; y < 3; y++ {
			reservedCoord := gridCoord{x: curr.x + x, y: curr.y + y}
			g.grid[reservedCoord] = n
		}
	}
	n.gridCoord = &curr
	return &curr, nil
}

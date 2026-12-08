package graph

import "errors"

type genericCoord struct {
	x int
	y int
}

type (
	gridCoord    genericCoord
	drawingCoord genericCoord
)

func (c gridCoord) equals(other gridCoord) bool {
	return c.x == other.x && c.y == other.y
}

func (c drawingCoord) equals(other drawingCoord) bool {
	return c.x == other.x && c.y == other.y
}

func (g *graph) lineToDrawing(line []gridCoord) []drawingCoord {
	dc := make([]drawingCoord, 0, len(line))
	for _, c := range line {
		dc = append(dc, g.gridToDrawingCoord(c))
	}
	return dc
}

type graph struct {
	nodes            []*node
	nodeIndex        map[string]*node
	edges            []*edge
	edgesFrom        map[string][]edge
	drawing          *drawing
	grid             map[gridCoord]*node
	edgeCounts       map[edgePair]int
	columnWidth      map[int]int
	rowHeight        map[int]int
	colPrefix        []int
	rowPrefix        []int
	coordsCached     bool
	styleClasses     map[string]styleClass
	styleType        string
	boxBorderPadding int
	graphDirection   string
	paddingX         int
	paddingY         int
	subgraphs        []*subgraph
	offsetX          int
	offsetY          int
	useASCII         bool
	astarSteps       int
	labelCheckSteps  int
}

type edgePair struct {
	from int
	to   int
}

func newEdgePair(from, to int) edgePair {
	if from < to {
		return edgePair{from: from, to: to}
	}
	return edgePair{from: to, to: from}
}

type subgraph struct {
	name     string
	label    graphLabel
	nodes    []*node
	parent   *subgraph
	children []*subgraph
	minX     int
	minY     int
	maxX     int
	maxY     int
}

func mkGraph(data *orderedMap[string, []textEdge], nodeSpecs map[string]graphNodeSpec) (graph, error) {
	d, err := tryMkDrawing(0, 0)
	if err != nil {
		return graph{}, err
	}
	g := graph{
		nodeIndex:    make(map[string]*node),
		edgesFrom:    make(map[string][]edge),
		drawing:      d,
		grid:         make(map[gridCoord]*node),
		edgeCounts:   make(map[edgePair]int),
		columnWidth:  make(map[int]int),
		rowHeight:    make(map[int]int),
		styleClasses: make(map[string]styleClass),
	}
	index := 0
	for _, entry := range data.entries() {
		nodeName := entry.key
		children := entry.value
		spec := nodeSpecs[nodeName]
		parentNode, err := g.getNode(nodeName)
		if err != nil {
			parentNode = &node{name: nodeName, label: spec.label, index: index, styleClassName: spec.styleClass}
			g.appendNode(parentNode)
			index++
		}
		for _, textEdge := range children {
			childSpec := nodeSpecs[textEdge.child.name]
			childNode, err := g.getNode(textEdge.child.name)
			if err != nil {
				childNode = &node{name: textEdge.child.name, label: childSpec.label, index: index, styleClassName: childSpec.styleClass}
				g.appendNode(childNode)
				index++
			}
			e := edge{
				from:            parentNode,
				to:              childNode,
				text:            textEdge.label,
				isBidirectional: textEdge.isBidirectional,
				stroke:          textEdge.stroke,
				head:            textEdge.head,
			}
			g.edges = append(g.edges, &e)
			g.edgesFrom[parentNode.name] = append(g.edgesFrom[parentNode.name], e)
		}
	}
	return g, nil
}

func (g *graph) setStyleClasses(properties *Properties) {
	g.styleClasses = *properties.styleClasses
	g.styleType = properties.styleType
	g.boxBorderPadding = properties.boxBorderPadding
	g.graphDirection = properties.graphDirection
	g.paddingX = properties.paddingX
	g.paddingY = properties.paddingY
	for _, n := range g.nodes {
		if n.styleClassName != "" {
			n.styleClass = g.styleClasses[n.styleClassName]
		}
	}
}

func (g *graph) setSubgraphs(textSubgraphs []*textSubgraph) {
	g.subgraphs = make([]*subgraph, 0, len(textSubgraphs))
	for _, tsg := range textSubgraphs {
		sg := &subgraph{
			name:     tsg.name,
			label:    tsg.label,
			nodes:    make([]*node, 0, len(tsg.nodes)),
			children: []*subgraph{},
		}
		for _, nodeName := range tsg.nodes {
			if n, err := g.getNode(nodeName); err == nil {
				sg.nodes = append(sg.nodes, n)
			}
		}
		g.subgraphs = append(g.subgraphs, sg)
	}

	for i, tsg := range textSubgraphs {
		sg := g.subgraphs[i]
		if tsg.parent != nil {
			for j, parentTsg := range textSubgraphs {
				if parentTsg == tsg.parent {
					sg.parent = g.subgraphs[j]
					break
				}
			}
		}
		for _, childTsg := range tsg.children {
			for j, checkTsg := range textSubgraphs {
				if checkTsg == childTsg {
					sg.children = append(sg.children, g.subgraphs[j])
					break
				}
			}
		}
	}
}

func (g *graph) createMapping() error {
	highestPositionPerLevel := map[int]int{}
	nodesFound := make(map[string]bool)
	rootNodes := []*node{}
	for _, n := range g.nodes {
		if !nodesFound[n.name] {
			rootNodes = append(rootNodes, n)
		}
		nodesFound[n.name] = true
		for _, child := range g.getChildren(n) {
			nodesFound[child.name] = true
		}
	}

	hasExternalRoots := false
	hasSubgraphRootsWithEdges := false
	for _, n := range rootNodes {
		if g.isNodeInAnySubgraph(n) {
			if len(g.getChildren(n)) > 0 {
				hasSubgraphRootsWithEdges = true
			}
		} else {
			hasExternalRoots = true
		}
	}

	shouldSeparate := g.graphDirection == dirLR && hasExternalRoots && hasSubgraphRootsWithEdges
	externalRootNodes := []*node{}
	subgraphRootNodes := []*node{}
	if shouldSeparate {
		for _, n := range rootNodes {
			if g.isNodeInAnySubgraph(n) {
				subgraphRootNodes = append(subgraphRootNodes, n)
			} else {
				externalRootNodes = append(externalRootNodes, n)
			}
		}
	} else {
		externalRootNodes = rootNodes
	}

	for _, n := range externalRootNodes {
		var req gridCoord
		if g.graphDirection == dirLR {
			req = gridCoord{x: 0, y: highestPositionPerLevel[0]}
		} else {
			req = gridCoord{x: highestPositionPerLevel[0], y: 0}
		}
		mappingCoord, err := g.reserveSpotInGrid(g.nodes[n.index], &req)
		if err != nil {
			return err
		}
		g.nodes[n.index].gridCoord = mappingCoord
		highestPositionPerLevel[0] += 4
	}

	if shouldSeparate && len(subgraphRootNodes) > 0 {
		const subgraphLevel = 4
		for _, n := range subgraphRootNodes {
			var req gridCoord
			if g.graphDirection == dirLR {
				req = gridCoord{x: subgraphLevel, y: highestPositionPerLevel[subgraphLevel]}
			} else {
				req = gridCoord{x: highestPositionPerLevel[subgraphLevel], y: subgraphLevel}
			}
			mappingCoord, err := g.reserveSpotInGrid(g.nodes[n.index], &req)
			if err != nil {
				return err
			}
			g.nodes[n.index].gridCoord = mappingCoord
			highestPositionPerLevel[subgraphLevel] += 4
		}
	}

	for _, n := range g.nodes {
		var childLevel int
		if g.graphDirection == dirLR {
			childLevel = n.gridCoord.x + 4
		} else {
			childLevel = n.gridCoord.y + 4
		}
		highestPosition := highestPositionPerLevel[childLevel]
		for _, child := range g.getChildren(n) {
			if child.gridCoord != nil {
				continue
			}
			var req gridCoord
			if anchor := g.mappedSubgraphSibling(child); anchor != nil {
				if g.graphDirection == dirLR {
					req = gridCoord{x: childLevel, y: anchor.y}
				} else {
					req = gridCoord{x: anchor.x, y: childLevel}
				}
			} else if g.graphDirection == dirLR {
				req = gridCoord{x: childLevel, y: highestPosition}
			} else {
				req = gridCoord{x: highestPosition, y: childLevel}
			}
			mappingCoord, err := g.reserveSpotInGrid(g.nodes[child.index], &req)
			if err != nil {
				return err
			}
			g.nodes[child.index].gridCoord = mappingCoord
			position := highestPosition + 4
			if g.graphDirection == dirLR {
				position = maxInt(position, mappingCoord.y+4)
			} else {
				position = maxInt(position, mappingCoord.x+4)
			}
			highestPositionPerLevel[childLevel] = position
		}
	}

	for _, n := range g.nodes {
		g.setColumnWidth(n)
	}

	g.layoutFanouts()
	for _, e := range g.edges {
		if e.fanout {
			continue
		}
		if err := g.determinePath(e); err != nil {
			return err
		}
		g.increaseGridSizeForPath(e.path)
		if err := g.determineLabelLine(e); err != nil {
			return err
		}
	}

	for _, n := range g.nodes {
		dc := g.gridToDrawingCoord(*n.gridCoord)
		g.nodes[n.index].setCoord(&dc)
		if _, err := g.nodes[n.index].setDrawing(*g); err != nil {
			return err
		}
	}
	if err := g.setDrawingSizeToGridConstraints(); err != nil {
		return err
	}

	g.calculateSubgraphBoundingBoxes()
	g.offsetDrawingForSubgraphs()
	return nil
}

func (g *graph) calculateSubgraphBoundingBoxes() {
	for _, sg := range g.subgraphs {
		g.calculateSubgraphBoundingBox(sg)
	}
	g.ensureSubgraphSpacing()
}

func (g *graph) isNodeInAnySubgraph(n *node) bool {
	for _, sg := range g.subgraphs {
		for _, sgNode := range sg.nodes {
			if sgNode == n {
				return true
			}
		}
	}
	return false
}

func (g *graph) mappedSubgraphSibling(n *node) *gridCoord {
	for i := len(g.subgraphs) - 1; i >= 0; i-- {
		sg := g.subgraphs[i]
		containsNode := false
		for _, sgNode := range sg.nodes {
			if sgNode == n {
				containsNode = true
				break
			}
		}
		if !containsNode {
			continue
		}
		for _, sgNode := range sg.nodes {
			if sgNode != n && sgNode.gridCoord != nil {
				return sgNode.gridCoord
			}
		}
	}
	return nil
}

func (g *graph) getNodeSubgraph(n *node) *subgraph {
	for _, sg := range g.subgraphs {
		for _, sgNode := range sg.nodes {
			if sgNode == n {
				return sg
			}
		}
	}
	return nil
}

func (g *graph) hasIncomingEdgeFromOutsideSubgraph(n *node) bool {
	nodeSubgraph := g.getNodeSubgraph(n)
	if nodeSubgraph == nil {
		return false
	}
	hasExternalEdge := false
	for _, e := range g.edges {
		if e.to == n && g.getNodeSubgraph(e.from) != nodeSubgraph {
			hasExternalEdge = true
			break
		}
	}
	if !hasExternalEdge {
		return false
	}
	for _, otherNode := range nodeSubgraph.nodes {
		if otherNode == n || otherNode.gridCoord == nil {
			continue
		}
		for _, e := range g.edges {
			if e.to == otherNode && g.getNodeSubgraph(e.from) != nodeSubgraph {
				if otherNode.gridCoord.y < n.gridCoord.y {
					return false
				}
				break
			}
		}
	}
	return true
}

func (g *graph) ensureSubgraphSpacing() {
	const minSpacing = 1
	rootSubgraphs := []*subgraph{}
	for _, sg := range g.subgraphs {
		if sg.parent == nil && len(sg.nodes) > 0 {
			rootSubgraphs = append(rootSubgraphs, sg)
		}
	}

	for i := 0; i < len(rootSubgraphs); i++ {
		for j := i + 1; j < len(rootSubgraphs); j++ {
			sg1 := rootSubgraphs[i]
			sg2 := rootSubgraphs[j]
			if sg1.minX < sg2.maxX && sg1.maxX > sg2.minX {
				if sg1.maxY >= sg2.minY-minSpacing && sg1.minY < sg2.minY {
					sg2.minY = sg1.maxY + minSpacing + 1
				} else if sg2.maxY >= sg1.minY-minSpacing && sg2.minY < sg1.minY {
					sg1.minY = sg2.maxY + minSpacing + 1
				}
			}
			if sg1.minY < sg2.maxY && sg1.maxY > sg2.minY {
				if sg1.maxX >= sg2.minX-minSpacing && sg1.minX < sg2.minX {
					sg2.minX = sg1.maxX + minSpacing + 1
				} else if sg2.maxX >= sg1.minX-minSpacing && sg2.minX < sg1.minX {
					sg1.minX = sg2.maxX + minSpacing + 1
				}
			}
		}
	}
}

func (g *graph) calculateSubgraphBoundingBox(sg *subgraph) {
	if len(sg.nodes) == 0 {
		return
	}

	minX := 1000000
	minY := 1000000
	maxX := -1000000
	maxY := -1000000

	for _, child := range sg.children {
		g.calculateSubgraphBoundingBox(child)
		if len(child.nodes) > 0 {
			minX = minInt(minX, child.minX)
			minY = minInt(minY, child.minY)
			maxX = maxInt(maxX, child.maxX)
			maxY = maxInt(maxY, child.maxY)
		}
	}

	for _, n := range sg.nodes {
		if n.drawingCoord == nil || n.drawing == nil {
			continue
		}
		nodeMinX := n.drawingCoord.x
		nodeMinY := n.drawingCoord.y
		nodeMaxX := nodeMinX + len(*n.drawing) - 1
		nodeMaxY := nodeMinY + len((*n.drawing)[0]) - 1
		minX = minInt(minX, nodeMinX)
		minY = minInt(minY, nodeMinY)
		maxX = maxInt(maxX, nodeMaxX)
		maxY = maxInt(maxY, nodeMaxY)
	}

	currentWidth := maxX - minX
	currentInnerWidth := currentWidth + 3
	if currentInnerWidth < sg.label.width {
		extraWidth := sg.label.width - currentInnerWidth
		minX -= extraWidth / 2
		maxX += extraWidth - (extraWidth / 2)
	}

	const subgraphPadding = 2
	subgraphLabelSpace := sg.label.contentHeight() + 1
	sg.minX = minX - subgraphPadding
	sg.minY = minY - subgraphPadding - subgraphLabelSpace
	sg.maxX = maxX + subgraphPadding
	sg.maxY = maxY + subgraphPadding
}

func (g *graph) offsetDrawingForSubgraphs() {
	if len(g.subgraphs) == 0 {
		return
	}
	minX := 0
	minY := 0
	for _, sg := range g.subgraphs {
		minX = minInt(minX, sg.minX)
		minY = minInt(minY, sg.minY)
	}
	offsetX := -minX
	offsetY := -minY
	if offsetX == 0 && offsetY == 0 {
		return
	}
	g.offsetX = offsetX
	g.offsetY = offsetY
	for _, sg := range g.subgraphs {
		sg.minX += offsetX
		sg.minY += offsetY
		sg.maxX += offsetX
		sg.maxY += offsetY
	}
	for _, n := range g.nodes {
		if n.drawingCoord != nil {
			n.drawingCoord.x += offsetX
			n.drawingCoord.y += offsetY
		}
	}
}

func (g *graph) draw() (*drawing, error) {
	if err := g.drawSubgraphs(); err != nil {
		return nil, err
	}
	for _, n := range g.nodes {
		if !n.drawn {
			if err := g.drawNode(n); err != nil {
				return nil, err
			}
		}
	}

	// Allocate 5 shared layer canvases once rather than 5 per edge, reducing
	// canvas allocations from O(E * W * H) to O(W * H).
	lineLayer, err := copyCanvas(g.drawing)
	if err != nil {
		return nil, err
	}
	cornerLayer, err := copyCanvas(g.drawing)
	if err != nil {
		return nil, err
	}
	arrowHeadLayer, err := copyCanvas(g.drawing)
	if err != nil {
		return nil, err
	}
	boxStartLayer, err := copyCanvas(g.drawing)
	if err != nil {
		return nil, err
	}
	labelLayer, err := copyCanvas(g.drawing)
	if err != nil {
		return nil, err
	}

	for _, e := range g.edges {
		if err := g.drawEdgeIntoLayers(e, lineLayer, boxStartLayer, arrowHeadLayer, cornerLayer, labelLayer); err != nil {
			return nil, err
		}
	}

	for _, layer := range []*drawing{lineLayer, cornerLayer, arrowHeadLayer, boxStartLayer, labelLayer} {
		merged, err := g.mergeDrawings(g.drawing, drawingCoord{0, 0}, layer)
		if err != nil {
			return nil, err
		}
		g.drawing = merged
	}

	if err := g.drawSubgraphLabels(); err != nil {
		return nil, err
	}
	return g.drawing, nil
}

func (g *graph) drawSubgraphs() error {
	sorted := g.sortSubgraphsByDepth()
	for _, sg := range sorted {
		sgDrawing, err := drawSubgraph(sg, *g)
		if err != nil {
			return err
		}
		offset := drawingCoord{sg.minX, sg.minY}
		merged, err := g.mergeDrawings(g.drawing, offset, sgDrawing)
		if err != nil {
			return err
		}
		g.drawing = merged
	}
	return nil
}

func (g *graph) drawSubgraphLabels() error {
	for _, sg := range g.subgraphs {
		if len(sg.nodes) == 0 {
			continue
		}
		labelDrawing, offset, err := drawSubgraphLabel(sg)
		if err != nil {
			return err
		}
		merged, err := g.mergeDrawings(g.drawing, offset, labelDrawing)
		if err != nil {
			return err
		}
		g.drawing = merged
	}
	return nil
}

func (g *graph) sortSubgraphsByDepth() []*subgraph {
	depths := make(map[*subgraph]int, len(g.subgraphs))
	for _, sg := range g.subgraphs {
		depths[sg] = g.getSubgraphDepth(sg)
	}
	sorted := make([]*subgraph, len(g.subgraphs))
	copy(sorted, g.subgraphs)
	for i := 0; i < len(sorted); i++ {
		for j := i + 1; j < len(sorted); j++ {
			if depths[sorted[i]] > depths[sorted[j]] {
				sorted[i], sorted[j] = sorted[j], sorted[i]
			}
		}
	}
	return sorted
}

func (g *graph) getSubgraphDepth(sg *subgraph) int {
	if sg.parent == nil {
		return 0
	}
	return 1 + g.getSubgraphDepth(sg.parent)
}

func (g *graph) getNode(nodeName string) (*node, error) {
	if n, ok := g.nodeIndex[nodeName]; ok {
		return n, nil
	}
	return &node{}, errors.New("node " + nodeName + " not found")
}

func (g *graph) appendNode(n *node) {
	g.nodes = append(g.nodes, n)
	g.nodeIndex[n.name] = n
}

func (g graph) getEdgesFromNode(n *node) []edge {
	return g.edgesFrom[n.name]
}

func (g *graph) getChildren(n *node) []*node {
	edges := g.getEdgesFromNode(n)
	children := make([]*node, 0, len(edges))
	for _, e := range edges {
		if e.from.name == n.name {
			children = append(children, e.to)
		}
	}
	return children
}

func (g *graph) invalidateCoordCache() {
	g.coordsCached = false
}

func (g *graph) ensureCoordCache() {
	if g.coordsCached {
		return
	}
	maxCol := 0
	for col := range g.columnWidth {
		if col > maxCol {
			maxCol = col
		}
	}
	maxRow := 0
	for row := range g.rowHeight {
		if row > maxRow {
			maxRow = row
		}
	}
	if cap(g.colPrefix) >= maxCol+2 {
		g.colPrefix = g.colPrefix[:maxCol+2]
	} else {
		g.colPrefix = make([]int, maxCol+2)
	}
	if cap(g.rowPrefix) >= maxRow+2 {
		g.rowPrefix = g.rowPrefix[:maxRow+2]
	} else {
		g.rowPrefix = make([]int, maxRow+2)
	}
	accX := 0
	for c := 0; c <= maxCol; c++ {
		g.colPrefix[c] = accX
		accX += g.columnWidth[c]
	}
	g.colPrefix[maxCol+1] = accX

	accY := 0
	for r := 0; r <= maxRow; r++ {
		g.rowPrefix[r] = accY
		accY += g.rowHeight[r]
	}
	g.rowPrefix[maxRow+1] = accY
	g.coordsCached = true
}

func (g *graph) gridToDrawingCoord(target gridCoord) drawingCoord {
	g.ensureCoordCache()
	var x int
	if target.x >= 0 && target.x < len(g.colPrefix) {
		x = g.colPrefix[target.x]
	} else {
		for column := 0; column < target.x; column++ {
			x += g.columnWidth[column]
		}
	}
	var y int
	if target.y >= 0 && target.y < len(g.rowPrefix) {
		y = g.rowPrefix[target.y]
	} else {
		for row := 0; row < target.y; row++ {
			y += g.rowHeight[row]
		}
	}
	return drawingCoord{
		x: x + g.columnWidth[target.x]/2 + g.offsetX,
		y: y + g.rowHeight[target.y]/2 + g.offsetY,
	}
}

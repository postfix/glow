package graph

type direction genericCoord

var (
	dirUp         = direction{1, 0}
	dirDown       = direction{1, 2}
	dirLeft       = direction{0, 1}
	dirRight      = direction{2, 1}
	dirUpperRight = direction{2, 0}
	dirUpperLeft  = direction{0, 0}
	dirLowerRight = direction{2, 2}
	dirLowerLeft  = direction{0, 2}
	dirMiddle     = direction{1, 1}
)

func (d direction) getOpposite() direction {
	switch d {
	case dirUp:
		return dirDown
	case dirDown:
		return dirUp
	case dirLeft:
		return dirRight
	case dirRight:
		return dirLeft
	case dirUpperRight:
		return dirLowerLeft
	case dirUpperLeft:
		return dirLowerRight
	case dirLowerRight:
		return dirUpperLeft
	case dirLowerLeft:
		return dirUpperRight
	case dirMiddle:
		return dirMiddle
	}
	panic("unknown direction")
}

func (c gridCoord) direction(dir direction) gridCoord {
	return gridCoord{x: c.x + dir.x, y: c.y + dir.y}
}

func (g graph) selfReferenceDirection() (direction, direction, direction, direction) {
	if g.graphDirection == dirLR {
		return dirRight, dirDown, dirDown, dirRight
	}
	return dirDown, dirRight, dirRight, dirDown
}

func (g graph) determineStartAndEndDir(e *edge) (direction, direction, direction, direction) {
	if e.from == e.to {
		return g.selfReferenceDirection()
	}
	d := determineDirection(genericCoord(*e.from.gridCoord), genericCoord(*e.to.gridCoord))
	var preferredDir, preferredOppositeDir, alternativeDir, alternativeOppositeDir direction

	isBackwards := false
	if g.graphDirection == dirLR {
		isBackwards = d == dirLeft || d == dirUpperLeft || d == dirLowerLeft
	} else {
		isBackwards = d == dirUp || d == dirUpperLeft || d == dirUpperRight
	}

	switch d {
	case dirLowerRight:
		if g.graphDirection == dirLR {
			preferredDir, preferredOppositeDir = dirDown, dirLeft
			alternativeDir, alternativeOppositeDir = dirRight, dirUp
		} else {
			preferredDir, preferredOppositeDir = dirRight, dirUp
			alternativeDir, alternativeOppositeDir = dirDown, dirLeft
		}
	case dirUpperRight:
		if g.graphDirection == dirLR {
			preferredDir, preferredOppositeDir = dirUp, dirLeft
			alternativeDir, alternativeOppositeDir = dirRight, dirDown
		} else {
			preferredDir, preferredOppositeDir = dirRight, dirDown
			alternativeDir, alternativeOppositeDir = dirUp, dirLeft
		}
	case dirLowerLeft:
		if g.graphDirection == dirLR {
			preferredDir, preferredOppositeDir = dirDown, dirDown
			alternativeDir, alternativeOppositeDir = dirLeft, dirUp
		} else {
			preferredDir, preferredOppositeDir = dirLeft, dirUp
			alternativeDir, alternativeOppositeDir = dirDown, dirRight
		}
	case dirUpperLeft:
		if g.graphDirection == dirLR {
			preferredDir, preferredOppositeDir = dirDown, dirDown
			alternativeDir, alternativeOppositeDir = dirLeft, dirDown
		} else {
			preferredDir, preferredOppositeDir = dirRight, dirRight
			alternativeDir, alternativeOppositeDir = dirUp, dirRight
		}
	default:
		if isBackwards {
			switch {
			case g.graphDirection == dirLR && d == dirLeft:
				preferredDir, preferredOppositeDir = dirDown, dirDown
				alternativeDir, alternativeOppositeDir = dirLeft, dirRight
			case g.graphDirection == dirTD && d == dirUp:
				preferredDir, preferredOppositeDir = dirRight, dirRight
				alternativeDir, alternativeOppositeDir = dirUp, dirDown
			default:
				preferredDir = d
				preferredOppositeDir = preferredDir.getOpposite()
				alternativeDir = d
				alternativeOppositeDir = preferredOppositeDir
			}
		} else {
			preferredDir = d
			preferredOppositeDir = preferredDir.getOpposite()
			alternativeDir = d
			alternativeOppositeDir = preferredOppositeDir
		}
	}
	return preferredDir, preferredOppositeDir, alternativeDir, alternativeOppositeDir
}

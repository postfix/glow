package graph

func minInt(x, y int) int {
	if x < y {
		return x
	}
	return y
}

func maxInt(x, y int) int {
	if x > y {
		return x
	}
	return y
}

func absInt(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func ceilDiv(x, y int) int {
	if x%y == 0 {
		return x / y
	}
	return x/y + 1
}

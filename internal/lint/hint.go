package lint

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// maxCodeLen keeps a hint readable when it quotes a long value.
const maxCodeLen = 80

// code puts text from a skill into a hint. Control characters are escaped, so
// a skill cannot add lines of its own to the output, which GitHub Actions would
// read as workflow commands.
func code(s string) string {
	if strings.ContainsFunc(s, unicode.IsControl) {
		s = strconv.Quote(s)
	}
	if utf8.RuneCountInString(s) > maxCodeLen {
		s = string([]rune(s)[:maxCodeLen]) + "..."
	}
	return "`" + s + "`"
}

// closest returns the candidate with the smallest edit distance to s, ignoring
// case, or "" when none is close enough to be a likely typo. Ties go to the
// candidate that sorts first.
func closest(s string, candidates []string) string {
	lower := strings.ToLower(s)
	limit := max(1, utf8.RuneCountInString(s)/3)
	best, bestDist := "", limit+1
	for _, c := range candidates {
		d := editDistance(lower, strings.ToLower(c))
		if d < bestDist || (d == bestDist && best != "" && c < best) {
			best, bestDist = c, d
		}
	}
	return best
}

// editDistance is the Levenshtein distance between a and b in code points.
func editDistance(a, b string) int {
	ar, br := []rune(a), []rune(b)
	row := make([]int, len(br)+1)
	for j := range row {
		row[j] = j
	}
	for i, x := range ar {
		diag := row[0]
		row[0] = i + 1
		for j, y := range br {
			cost := 1
			if x == y {
				cost = 0
			}
			next := min(diag+cost, row[j]+1, row[j+1]+1)
			diag, row[j+1] = row[j+1], next
		}
	}
	return row[len(br)]
}

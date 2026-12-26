package flow

import (
	"fmt"
	"strings"
)

// Counting is a query with one row, about how many rows go in and out of a block.
type Counting struct {
	SQL string
	// In are the blocks that it reads, whose numbers are the first ones. The next is of the rows that
	// it gives, and a join has one more: how many of the keys that it found are more than once on the
	// second side, each of which makes more rows out of one.
	In []string
}

// Count writes the query that counts the rows of a block and of the ones that it reads.
func Count(f *Flow, id string) (*Counting, error) {
	part, err := f.Until(id)
	if err != nil {
		return nil, err
	}
	ordered, err := part.ordered()
	if err != nil {
		return nil, err
	}
	with, err := parts(ordered)
	if err != nil {
		return nil, err
	}
	block := part.Find(id)
	counting := &Counting{In: []string{}}
	var numbers []string
	rows := func(of string) {
		numbers = append(numbers, fmt.Sprintf("(SELECT count(*) FROM %s) AS n%d", quoted(of), len(numbers)))
	}
	for _, from := range block.reads() {
		if other := part.Find(from); other != nil {
			counting.In = append(counting.In, other.ID)
			rows(other.ID)
		}
	}
	rows(block.ID)
	if block.Kind == Join {
		var on, keys []string
		for _, match := range block.On {
			on = append(on, "l."+quoted(match.Left)+" = r."+quoted(match.Right))
			keys = append(keys, "r."+quoted(match.Right))
		}
		numbers = append(numbers, fmt.Sprintf("(SELECT count(*) FROM (SELECT count(*) AS n FROM %s AS r WHERE EXISTS (SELECT 1 FROM %s AS l WHERE %s) GROUP BY %s HAVING count(*) > 1) AS k) AS n%d",
			quoted(block.From[1]), quoted(block.From[0]), strings.Join(on, " AND "), strings.Join(keys, ", "), len(numbers)))
	}
	counting.SQL = with + "SELECT " + strings.Join(numbers, ", ")

	return counting, nil
}

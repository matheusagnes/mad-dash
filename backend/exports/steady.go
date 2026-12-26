package exports

import "app/engine/sheet"

// enough is how many rows are seen before the first one is written, to know how many decimals
// each column has. A number after them that needs more only changes the ones that follow it.
// It is what a table asks for at a time, so that the size of the file is known after the first.
const enough = 500

// steady gives what goes to a file with the same decimals in all the numbers of a column.
type steady[T any] struct {
	cells    func(T) []sheet.Cell
	write    func(T) error
	decimals sheet.Decimals
	seen     []T // nil after the first ones
	isOpen   bool
}

func (s *steady[T]) add(one T) error {
	s.decimals.See(s.cells(one))
	if s.isOpen {
		return s.give(one)
	}
	if s.seen = append(s.seen, one); len(s.seen) < enough {
		return nil
	}

	return s.flush()
}

// flush writes what waits. Whatever else goes to the file comes after it.
func (s *steady[T]) flush() error {
	seen := s.seen
	s.seen, s.isOpen = nil, true
	for _, one := range seen {
		if err := s.give(one); err != nil {
			return err
		}
	}

	return nil
}

func (s *steady[T]) give(one T) error {
	s.decimals.Set(s.cells(one))

	return s.write(one)
}

package pgstore

import (
	"context"
	"fmt"
)

// Page selects a window of a list query.
type Page struct {
	Offset int
	Limit  int // 0 means no limit
}

// NewPage builds a Page from optional query parameters. A nil offset is 0 and a nil limit is defaultLimit.
// An explicit value stays as it is, 0 included.
func NewPage(offset, limit *int, defaultLimit int) Page {
	p := Page{Limit: defaultLimit}
	if offset != nil {
		p.Offset = *offset
	}

	if limit != nil {
		p.Limit = *limit
	}

	return p
}

// Result is one page of rows plus the total count without the window.
type Result[T any] struct {
	Items []T
	Total int
}

// List runs query, a SELECT without LIMIT or OFFSET, for one page and counts all of its rows in a second query.
func List[T any](
	ctx context.Context, db DBTX, p Page, scan func(Scanner) (T, error), query string, args ...any,
) (Result[T], error) {
	var total int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM (`+query+`) q`, args...).Scan(&total); err != nil {
		return Result[T]{}, fmt.Errorf("count: %w", err)
	}

	// LIMIT NULL returns every row.
	var limit *int
	if p.Limit > 0 {
		limit = &p.Limit
	}
	n := len(args)
	paged := fmt.Sprintf(`%s LIMIT $%d OFFSET $%d`, query, n+1, n+2)
	items, err := Query(ctx, db, scan, paged, append(args, limit, p.Offset)...)
	if err != nil {
		return Result[T]{}, err
	}
	return Result[T]{Items: items, Total: total}, nil
}

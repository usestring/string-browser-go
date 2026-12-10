package stringbrowser

import (
	"context"
	"iter"
	"net/url"
	"strconv"
)

// Page is one page of a list. NextCursor is empty on the last page; pass it as the next call's
// Cursor to read on.
type Page[T any] struct {
	Items      []T
	NextCursor string
}

// fetchPage reads one page from a cursor.
type fetchPage[T any] func(ctx context.Context, cursor string) (*Page[T], error)

// all iterates every item across pages, fetching the next page only when the loop reaches it.
func all[T any](ctx context.Context, start string, fetch fetchPage[T]) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		cursor := start // per iteration, so ranging twice reads from the start twice
		for {
			page, err := fetch(ctx, cursor)
			if err != nil {
				var zero T
				yield(zero, err)
				return
			}
			for _, it := range page.Items {
				if !yield(it, nil) {
					return
				}
			}
			if page.NextCursor == "" || len(page.Items) == 0 {
				return
			}
			cursor = page.NextCursor
		}
	}
}

func pageQuery(cursor string, limit int) url.Values {
	q := url.Values{}
	if cursor != "" {
		q.Set("cursor", cursor)
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	return q
}

func addLabels(q url.Values, labels map[string]string) {
	for k, v := range labels {
		q.Set("labels."+k, v)
	}
}

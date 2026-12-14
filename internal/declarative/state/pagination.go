package state

import (
	"context"

	"github.com/kong/kongctl/internal/util/pagination"
)

// PageMeta contains pagination metadata from API responses.
type PageMeta = pagination.PageMeta

type PaginatedLister[T any] func(ctx context.Context, pageSize, pageNumber int64) ([]T, *PageMeta, error)

// PaginateAll counts raw rows so filtering and API page-size caps cannot hide pages.
func PaginateAll[T any](ctx context.Context, lister PaginatedLister[T]) ([]T, error) {
	return (pagination.NumberedReader[T]{Fetch: pagination.NumberedLister[T](lister)}).All(ctx, 100)
}

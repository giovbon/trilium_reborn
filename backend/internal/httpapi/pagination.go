package httpapi

import (
	"fmt"
	"net/http"
	"strconv"
)

const (
	defaultPageSize = 100
	searchPageSize  = 50
	maxPageSize     = 500
	maxPageOffset   = 1_000_000
)

type pagination struct {
	Limit  int
	Offset int
}

func parsePagination(r *http.Request, defaultLimit int) (pagination, error) {
	page := pagination{Limit: defaultLimit}
	query := r.URL.Query()

	if raw := query.Get("limit"); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > maxPageSize {
			return pagination{}, fmt.Errorf("limit must be between 1 and %d", maxPageSize)
		}
		page.Limit = limit
	}
	if raw := query.Get("offset"); raw != "" {
		offset, err := strconv.Atoi(raw)
		if err != nil || offset < 0 || offset > maxPageOffset {
			return pagination{}, fmt.Errorf("offset must be between 0 and %d", maxPageOffset)
		}
		page.Offset = offset
	}
	return page, nil
}

func writePageHeaders(w http.ResponseWriter, page pagination, total int64) {
	w.Header().Set("X-Total-Count", strconv.FormatInt(total, 10))
	w.Header().Set("X-Limit", strconv.Itoa(page.Limit))
	w.Header().Set("X-Offset", strconv.Itoa(page.Offset))
	w.Header().Set("X-Has-More", strconv.FormatBool(int64(page.Offset+page.Limit) < total))
}

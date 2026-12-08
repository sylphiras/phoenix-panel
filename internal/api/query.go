package api

import (
	"fmt"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// ListQuery reproduces spatie/laravel-query-builder (filter[...] and sort)
// plus Laravel pagination (page, per_page) as used by Pterodactyl.
type ListQuery struct {
	// Where holds SQL conditions joined with AND, with Args as bindings.
	Where []string
	Args  []any
	// OrderBy is an SQL ORDER BY clause without the keywords, or "".
	OrderBy string
	Page    int
	PerPage int
}

// FilterKind selects how a filter matches.
type FilterKind int

const (
	// FilterPartial is spatie's default: LOWER(col) LIKE %value%.
	FilterPartial FilterKind = iota
	// FilterExact matches col = value (AllowedFilter::exact).
	FilterExact
	// FilterCallback calls Filter.Callback (AllowedFilter::callback).
	FilterCallback
)

// Filter is an allowed filter. Column defaults to Name.
type Filter struct {
	Name   string
	Column string
	Kind   FilterKind
	// Callback returns an SQL condition and its arguments for the raw value.
	Callback func(value string) (string, []any)
}

// Sort is an allowed sort. Column defaults to Name.
type Sort struct {
	Name   string
	Column string
}

// ListOptions configures ParseListQuery.
type ListOptions struct {
	Filters []Filter
	Sorts   []Sort
	// DefaultPerPage applies when per_page is missing (Pterodactyl uses 50
	// in the Application API).
	DefaultPerPage int
	// Table qualifies columns, as Eloquent's qualifyColumn does.
	Table string
}

// ParseListQuery reads filter[x], sort, page and per_page from a request.
func ParseListQuery(r *http.Request, opts ListOptions) (*ListQuery, error) {
	q := r.URL.Query()
	lq := &ListQuery{}

	// Filters.
	requested := map[string]string{}
	var names []string
	for key, vals := range q {
		if !strings.HasPrefix(key, "filter[") || !strings.HasSuffix(key, "]") {
			continue
		}
		name := key[len("filter[") : len(key)-1]
		requested[name] = vals[len(vals)-1]
		names = append(names, name)
	}
	if len(names) > 0 && opts.Filters != nil {
		allowed := map[string]Filter{}
		var allowedNames []string
		for _, f := range opts.Filters {
			allowed[f.Name] = f
			allowedNames = append(allowedNames, f.Name)
		}
		sort.Strings(names)
		var unknown []string
		for _, n := range names {
			if _, ok := allowed[n]; !ok {
				unknown = append(unknown, n)
			}
		}
		if len(unknown) > 0 {
			return nil, NewError(http.StatusBadRequest, "InvalidFilterQuery", fmt.Sprintf(
				"Requested filter(s) `%s` are not allowed. Allowed filter(s) are `%s`.",
				strings.Join(unknown, ", "), strings.Join(allowedNames, ", ")))
		}
		// Apply in the allowed order, as spatie does.
		for _, f := range opts.Filters {
			raw, ok := requested[f.Name]
			if !ok {
				continue
			}
			col := qualify(opts.Table, f.Column, f.Name)
			values := filterValues(raw)
			switch f.Kind {
			case FilterCallback:
				cond, args := f.Callback(raw)
				lq.Where = append(lq.Where, cond)
				lq.Args = append(lq.Args, args...)
			case FilterExact:
				if len(values) == 1 {
					lq.Where = append(lq.Where, col+" = ?")
					lq.Args = append(lq.Args, values[0])
				} else {
					lq.Where = append(lq.Where, col+" IN ("+placeholders(len(values))+")")
					for _, v := range values {
						lq.Args = append(lq.Args, v)
					}
				}
			default:
				var nonEmpty []string
				for _, v := range values {
					if v != "" {
						nonEmpty = append(nonEmpty, v)
					}
				}
				if len(values) > 1 && len(nonEmpty) == 0 {
					continue
				}
				if len(values) == 1 {
					nonEmpty = values
				}
				var ors []string
				for _, v := range nonEmpty {
					ors = append(ors, "LOWER("+col+") LIKE ?")
					lq.Args = append(lq.Args, "%"+escapeLike(strings.ToLower(v))+"%")
				}
				lq.Where = append(lq.Where, "("+strings.Join(ors, " OR ")+")")
			}
		}
	}

	// Sorts.
	if raw := q.Get("sort"); raw != "" && opts.Sorts != nil {
		allowed := map[string]Sort{}
		var allowedNames []string
		for _, s := range opts.Sorts {
			allowed[s.Name] = s
			allowedNames = append(allowedNames, s.Name)
		}
		var unknown, parts []string
		for _, field := range strings.Split(raw, ",") {
			if field == "" {
				continue
			}
			dir := "ASC"
			name := field
			if strings.HasPrefix(field, "-") {
				dir, name = "DESC", field[1:]
			}
			s, ok := allowed[name]
			if !ok {
				unknown = append(unknown, name)
				continue
			}
			parts = append(parts, qualify(opts.Table, s.Column, s.Name)+" "+dir)
		}
		if len(unknown) > 0 {
			return nil, NewError(http.StatusBadRequest, "InvalidSortQuery", fmt.Sprintf(
				"Requested sort(s) `%s` is not allowed. Allowed sort(s) are `%s`.",
				strings.Join(unknown, ", "), strings.Join(allowedNames, ", ")))
		}
		lq.OrderBy = strings.Join(parts, ", ")
	}

	lq.Page, lq.PerPage = ParsePagination(q, opts.DefaultPerPage)
	return lq, nil
}

// ParsePagination returns page and per_page with Laravel's fallbacks.
func ParsePagination(q url.Values, defaultPerPage int) (page, perPage int) {
	page = 1
	if p, err := strconv.Atoi(q.Get("page")); err == nil && p >= 1 {
		page = p
	}
	perPage = defaultPerPage
	if raw, ok := q["per_page"]; ok {
		// Eloquent falls back to the model default of 15 for falsy values.
		perPage = 15
		if n, err := strconv.Atoi(raw[len(raw)-1]); err == nil && n > 0 {
			perPage = n
		}
	}
	return page, perPage
}

// WhereSQL returns " WHERE ..." or "".
func (lq *ListQuery) WhereSQL() string {
	if len(lq.Where) == 0 {
		return ""
	}
	return " WHERE " + strings.Join(lq.Where, " AND ")
}

// OrderSQL returns " ORDER BY ..." or the fallback ("" for none).
func (lq *ListQuery) OrderSQL(fallback string) string {
	if lq.OrderBy != "" {
		return " ORDER BY " + lq.OrderBy
	}
	if fallback != "" {
		return " ORDER BY " + fallback
	}
	return ""
}

// LimitSQL returns the LIMIT/OFFSET clause for the current page.
func (lq *ListQuery) LimitSQL() string {
	return fmt.Sprintf(" LIMIT %d OFFSET %d", lq.PerPage, (lq.Page-1)*lq.PerPage)
}

// Pagination builds Fractal's pagination meta. count is the number of items
// on this page; base is the request URL without query string.
func Pagination(r *http.Request, total, count, page, perPage int) map[string]any {
	return pagination(r, total, count, page, perPage, false)
}

// PaginationWithQuery is Pagination for paginators that call
// ->appends($request->query()): links keep the other query parameters.
func PaginationWithQuery(r *http.Request, total, count, page, perPage int) map[string]any {
	return pagination(r, total, count, page, perPage, true)
}

func pagination(r *http.Request, total, count, page, perPage int, keepQuery bool) map[string]any {
	last := int(math.Max(1, math.Ceil(float64(total)/float64(perPage))))
	type links struct {
		Previous string `json:"previous,omitempty"`
		Next     string `json:"next,omitempty"`
	}
	var l links
	base := RequestURL(r)
	link := func(p int) string {
		if !keepQuery {
			return base + "?page=" + strconv.Itoa(p)
		}
		return base + "?" + phpQuery(r.URL.RawQuery, p)
	}
	if page > 1 {
		l.Previous = link(page - 1)
	}
	if page < last {
		l.Next = link(page + 1)
	}
	type pagination struct {
		Total       int   `json:"total"`
		Count       int   `json:"count"`
		PerPage     int   `json:"per_page"`
		CurrentPage int   `json:"current_page"`
		TotalPages  int   `json:"total_pages"`
		Links       links `json:"links"`
	}
	return map[string]any{"pagination": pagination{total, count, perPage, page, last, l}}
}

// RequestURL is the absolute URL of the request without its query string.
func RequestURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	return scheme + "://" + r.Host + r.URL.Path
}

func filterValues(raw string) []string {
	if raw == "true" {
		return []string{"1"}
	}
	if raw == "false" {
		return []string{""}
	}
	if strings.Contains(raw, ",") {
		return strings.Split(raw, ",")
	}
	return []string{raw}
}

func qualify(table, column, name string) string {
	if column == "" {
		column = name
	}
	if strings.ContainsAny(column, "`.(") {
		return column
	}
	if table == "" {
		return "`" + column + "`"
	}
	return "`" + table + "`.`" + column + "`"
}

func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `_`, `\_`, `%`, `\%`).Replace(s)
}

// phpQuery rebuilds a query string like Laravel's paginator: the original
// parameters in order with "page" replaced (or appended), encoded the way
// http_build_query encodes them.
func phpQuery(raw string, page int) string {
	var parts []string
	replaced := false
	for _, kv := range strings.Split(raw, "&") {
		if kv == "" {
			continue
		}
		k, v, _ := strings.Cut(kv, "=")
		dk, _ := url.QueryUnescape(k)
		dv, _ := url.QueryUnescape(v)
		if dk == "page" {
			if replaced {
				continue
			}
			dv, replaced = strconv.Itoa(page), true
		}
		parts = append(parts, url.QueryEscape(dk)+"="+url.QueryEscape(dv))
	}
	if !replaced {
		parts = append(parts, "page="+strconv.Itoa(page))
	}
	return strings.Join(parts, "&")
}

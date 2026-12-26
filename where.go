package pgxmql

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"

	"github.com/hashicorp/mql"
	"github.com/jackc/pgx/v5"
)

var _ pgx.QueryRewriter = (*WhereClause)(nil)

// WhereClause is a pgx.QueryRewriter that rewrites queries to include a filter.
type WhereClause struct {
	// Condition is the where clause condition
	Condition string
	// Model is the database model
	Model any

	err error
}

// RewriteQuery implements pgx.QueryRewriter.
func (x *WhereClause) RewriteQuery(_ context.Context, _ *pgx.Conn, query string, args []any) (string, []any, error) {
	if x == nil {
		return query, args, nil
	}
	if x.err != nil {
		return "", nil, x.err
	}

	// prepare the query
	query = x.replaceVoid(query)
	// if we don't have a $1 placeholder, decrement existing query parameters
	if !hasPlaceholder(query, 1) {
		query = shiftPlaceholders(query, -1)
	}

	outArgs := args
	if x.Condition != "" {
		if x.Model == nil {
			return "", nil, fmt.Errorf("pgxmql: model must not be nil")
		}
		// parse the filter expression
		clause, err := mql.Parse(x.Condition, x.Model, x.options()...)
		if err != nil {
			return "", nil, fmt.Errorf("pgxmql: %w", err)
		}

		if len(args) > 0 {
			clause.Condition = shiftPlaceholders(clause.Condition, len(args))
		}
		// append the filter args to a copy so the caller's backing array is never mutated
		if len(clause.Args) > 0 {
			outArgs = make([]any, len(args)+len(clause.Args))
			copy(outArgs, args)
			copy(outArgs[len(args):], clause.Args)
		}
		// inject the clause into the query
		query = x.replaceCond(query, clause.Condition)
	} else {
		query = x.replaceCond(query, "TRUE")
	}

	return query, outArgs, nil
}

func (x *WhereClause) replaceVoid(query string) string {
	return strings.Replace(query, "$1::void IS NULL", "/* :condition */", 1)
}

func (x *WhereClause) replaceCond(query string, condition string) string {
	if strings.Contains(query, "/* :condition */") {
		return strings.Replace(query, "/* :condition */", condition, 1)
	}
	return strings.Replace(query, "-- :condition", condition, 1)
}

// hasPlaceholder reports whether s contains an active $target placeholder
// outside string literals, quoted identifiers, dollar-quoted strings, and
// SQL comments.
func hasPlaceholder(s string, target int) bool {
	found := false
	scanSQLPlaceholders(s, func(raw string, n int, ok bool) string {
		if ok && n == target {
			found = true
		}
		return raw
	})
	return found
}

// shiftPlaceholders shifts every active $N placeholder in s by delta,
// skipping string literals, quoted identifiers, dollar-quoted strings, and
// SQL comments.
func shiftPlaceholders(s string, delta int) string {
	if delta == 0 {
		return s
	}
	return scanSQLPlaceholders(s, func(raw string, n int, ok bool) string {
		if !ok || n <= 0 {
			return raw
		}
		if delta > 0 && n > math.MaxInt-delta {
			return raw
		}
		shifted := n + delta
		if shifted <= 0 {
			return raw
		}
		return "$" + strconv.Itoa(shifted)
	})
}

func scanSQLPlaceholders(s string, onPlaceholder func(raw string, n int, ok bool) string) string {
	var b strings.Builder
	b.Grow(len(s))

	i := 0
	for i < len(s) {
		c := s[i]
		switch {
		case c == '\'':
			j := skipSingleQuoted(s, i)
			b.WriteString(s[i:j])
			i = j
		case c == '"':
			j := skipDoubleQuoted(s, i)
			b.WriteString(s[i:j])
			i = j
		case c == '-' && i+1 < len(s) && s[i+1] == '-':
			j := skipLineComment(s, i)
			b.WriteString(s[i:j])
			i = j
		case c == '/' && i+1 < len(s) && s[i+1] == '*':
			j := skipBlockComment(s, i)
			b.WriteString(s[i:j])
			i = j
		case c == '$':
			if i+1 < len(s) && isDigit(s[i+1]) {
				j := i + 1
				for j < len(s) && isDigit(s[j]) {
					j++
				}
				raw := s[i:j]
				n, err := strconv.Atoi(s[i+1 : j])
				b.WriteString(onPlaceholder(raw, n, err == nil))
				i = j
				continue
			}
			if j, ok := skipDollarQuoted(s, i); ok {
				b.WriteString(s[i:j])
				i = j
				continue
			}
			b.WriteByte(c)
			i++
		default:
			b.WriteByte(c)
			i++
		}
	}
	return b.String()
}

func skipSingleQuoted(s string, i int) int {
	j := i + 1
	for j < len(s) {
		if s[j] == '\'' {
			if j+1 < len(s) && s[j+1] == '\'' {
				j += 2
				continue
			}
			return j + 1
		}
		j++
	}
	return j
}

func skipDoubleQuoted(s string, i int) int {
	j := i + 1
	for j < len(s) {
		if s[j] == '"' {
			if j+1 < len(s) && s[j+1] == '"' {
				j += 2
				continue
			}
			return j + 1
		}
		j++
	}
	return j
}

func skipLineComment(s string, i int) int {
	j := i + 2
	for j < len(s) && s[j] != '\n' {
		j++
	}
	if j < len(s) {
		j++
	}
	return j
}

func skipBlockComment(s string, i int) int {
	j := i + 2
	depth := 1
	for j < len(s) && depth > 0 {
		switch {
		case j+1 < len(s) && s[j] == '/' && s[j+1] == '*':
			depth++
			j += 2
		case j+1 < len(s) && s[j] == '*' && s[j+1] == '/':
			depth--
			j += 2
		default:
			j++
		}
	}
	return j
}

func skipDollarQuoted(s string, i int) (int, bool) {
	j := i + 1
	for j < len(s) {
		c := s[j]
		if c == '$' {
			break
		}
		if isAlpha(c) || c == '_' || (j > i+1 && isDigit(c)) {
			j++
			continue
		}
		return i, false
	}
	if j >= len(s) || s[j] != '$' {
		return i, false
	}
	tag := s[i : j+1]
	k := j + 1
	idx := strings.Index(s[k:], tag)
	if idx < 0 {
		return len(s), true
	}
	return k + idx + len(tag), true
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }
func isAlpha(c byte) bool { return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') }

func (x *WhereClause) options() []mql.Option {
	table := make(map[string]string)
	model := make(map[string]string)
	exclude := []string{}

	key := func(name string) string {
		return strings.ReplaceAll(strings.ToLower(name), "-", "")
	}

	// Get the type of the struct
	t := reflect.TypeOf(x.Model)
	if t == nil {
		return []mql.Option{mql.WithPgPlaceholders()}
	}
	// obtain the underlying type if it's a pointer
	if t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	// Ensure it's a struct
	if t.Kind() == reflect.Struct {
		// Iterate over struct fields
		for i := range t.NumField() {
			field := t.Field(i)
			if !field.IsExported() {
				continue
			}
			fname := key(field.Name)

			// let's find the column name (strip tag options like ",omitempty")
			column, _, _ := strings.Cut(field.Tag.Get("db"), ",")
			if column != "" && column != "-" {
				// map the field to the table column
				table[fname] = column

				// let's find the json prop (strip tag options like ",omitempty")
				prop, _, _ := strings.Cut(field.Tag.Get("json"), ",")
				if prop != "" && prop != "-" {
					// maps the json property to the model property
					model[prop] = fname
				}
			} else {
				// if the db tag is empty or "-", exclude the field.
				// hashicorp/mql WithIgnoredFields matches Go struct field names case-sensitively.
				exclude = append(exclude, field.Name)
			}
		}
	}

	return []mql.Option{
		mql.WithPgPlaceholders(),
		mql.WithColumnMap(model),
		mql.WithTableColumnMap(table),
		mql.WithIgnoredFields(exclude...),
	}
}

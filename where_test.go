package pgxmql_test

import (
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pgx-contrib/pgxmql"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	. "github.com/pgx-contrib/pgxmql/fake"
)

var _ = Describe("WhereClause", func() {
	type User struct {
		ID       string `db:"id_db"`
		Role     string `db:"role_db"`
		Password string `db:"-"`
		Company  string `db:"company_db" json:"company_json"`
	}

	var clause *pgxmql.WhereClause

	BeforeEach(func() {
		clause = &pgxmql.WhereClause{
			Condition: "role = 'root' and company_json % 'TSLA'",
			Model:     &User{},
		}
	})

	Describe("RewriteQuery", func() {
		It("rewrites the query successfully", func(ctx SpecContext) {
			query := NewFakeQuery("001.sql", "007", "Google", nil, nil)
			querySQL, queryArgs, err := clause.RewriteQuery(ctx, nil, query.SQL, query.Arguments)

			Expect(err).NotTo(HaveOccurred())
			Expect(querySQL).To(ContainSubstring("role_db=$5"))
			Expect(querySQL).To(ContainSubstring("company_db like $6"))
			Expect(queryArgs).To(HaveLen(6))
		})

		When("the expression is empty", func() {
			BeforeEach(func() {
				clause.Condition = ""
			})

			It("rewrites the query successfully", func(ctx SpecContext) {
				query := NewFakeQuery("001.sql", "007", "Google", nil, nil)
				querySQL, queryArgs, err := clause.RewriteQuery(ctx, nil, query.SQL, query.Arguments)
				Expect(err).NotTo(HaveOccurred())
				Expect(querySQL).To(ContainSubstring("TRUE"))
				Expect(queryArgs).To(HaveLen(4))
			})
		})

		When("the expression is invalid", func() {
			BeforeEach(func() {
				clause.Condition = "first_name = 'John'"
			})

			It("returns an error", func(ctx SpecContext) {
				query := NewFakeQuery("001.sql", "007", "Google", nil, nil)
				querySQL, queryArgs, err := clause.RewriteQuery(ctx, nil, query.SQL, query.Arguments)
				Expect(err).To(MatchError(ContainSubstring(`invalid column "first_name"`)))
				Expect(querySQL).To(BeEmpty())
				Expect(queryArgs).To(BeEmpty())
			})
		})

		When("the model is a non-pointer value", func() {
			BeforeEach(func() {
				clause.Model = User{}
			})

			It("rewrites the query successfully", func(ctx SpecContext) {
				query := NewFakeQuery("001.sql", "007", "Google", nil, nil)
				querySQL, queryArgs, err := clause.RewriteQuery(ctx, nil, query.SQL, query.Arguments)

				Expect(err).NotTo(HaveOccurred())
				Expect(querySQL).To(ContainSubstring("role_db=$5"))
				Expect(querySQL).To(ContainSubstring("company_db like $6"))
				Expect(queryArgs).To(HaveLen(6))
			})
		})

		When("the model has no db tags", func() {
			BeforeEach(func() {
				type NoTagModel struct {
					ID   string
					Name string
				}
				clause = &pgxmql.WhereClause{
					Condition: "",
					Model:     &NoTagModel{},
				}
			})

			It("rewrites the query with TRUE", func(ctx SpecContext) {
				query := NewFakeQuery("001.sql", "007", "Google", nil, nil)
				querySQL, queryArgs, err := clause.RewriteQuery(ctx, nil, query.SQL, query.Arguments)

				Expect(err).NotTo(HaveOccurred())
				Expect(querySQL).To(ContainSubstring("TRUE"))
				Expect(queryArgs).To(HaveLen(4))
			})
		})

		When("the query has no params besides the void placeholder", func() {
			It("rewrites the query without shifting clause args", func(ctx SpecContext) {
				rawQuery := "SELECT * FROM users WHERE $1::void IS NULL"
				querySQL, queryArgs, err := clause.RewriteQuery(ctx, nil, rawQuery, nil)

				Expect(err).NotTo(HaveOccurred())
				Expect(querySQL).To(ContainSubstring("role_db=$1"))
				Expect(querySQL).To(ContainSubstring("company_db like $2"))
				Expect(queryArgs).To(HaveLen(2))
			})
		})

		When("the receiver is nil", func() {
			It("returns the original query and args without panicking", func(ctx SpecContext) {
				var nilClause *pgxmql.WhereClause
				baseArgs := []any{"a"}
				rawQuery := "SELECT * FROM users WHERE $1::void IS NULL"

				querySQL, queryArgs, err := nilClause.RewriteQuery(ctx, nil, rawQuery, baseArgs)
				Expect(err).NotTo(HaveOccurred())
				Expect(querySQL).To(Equal(rawQuery))
				Expect(queryArgs).To(Equal(baseArgs))
			})
		})

		When("the model is nil with a non-empty condition", func() {
			BeforeEach(func() {
				clause.Model = nil
			})

			It("returns an error instead of panicking", func(ctx SpecContext) {
				rawQuery := "SELECT * FROM users WHERE $1::void IS NULL"
				_, _, err := clause.RewriteQuery(ctx, nil, rawQuery, nil)
				Expect(err).To(MatchError(ContainSubstring("model must not be nil")))
			})
		})

		When("the query has $10 without $1 after void removal", func() {
			It("decrements $10 to $9 instead of mistaking $10 for $1", func(ctx SpecContext) {
				rawQuery := "SELECT * FROM users WHERE $1::void IS NULL AND x = $10"
				args := make([]any, 9)
				querySQL, queryArgs, err := clause.RewriteQuery(ctx, nil, rawQuery, args)

				Expect(err).NotTo(HaveOccurred())
				Expect(querySQL).To(ContainSubstring("AND x = $9"))
				Expect(querySQL).To(ContainSubstring("role_db=$10"))
				Expect(querySQL).To(ContainSubstring("company_db like $11"))
				Expect(queryArgs).To(HaveLen(11))
			})
		})

		When("the query has $N inside literals and comments", func() {
			It("only shifts active placeholders", func(ctx SpecContext) {
				rawQuery := `SELECT '$2', "$2", $tag$$2$tag$ FROM users -- $2
					/* $2 */ WHERE $1::void IS NULL AND id = $2`
				querySQL, queryArgs, err := clause.RewriteQuery(ctx, nil, rawQuery, []any{"007"})

				Expect(err).NotTo(HaveOccurred())
				Expect(querySQL).To(ContainSubstring(`'$2'`))
				Expect(querySQL).To(ContainSubstring(`"$2"`))
				Expect(querySQL).To(ContainSubstring(`$tag$$2$tag$`))
				Expect(querySQL).To(ContainSubstring(`-- $2`))
				Expect(querySQL).To(ContainSubstring(`/* $2 */`))
				Expect(querySQL).To(ContainSubstring(`AND id = $1`))
				Expect(querySQL).To(ContainSubstring(`role_db=$2`))
				Expect(queryArgs).To(HaveLen(3))
			})
		})

		When("the model has struct tag options and unexported fields", func() {
			type TaggedUser struct {
				ID       string `db:"id_db,omitempty"`
				Company  string `db:"company_db,omitempty" json:"company_json,omitempty"`
				Password string `db:"-" json:"secret_pw"`
				internal string
			}

			It("strips tag options, ignores unexported fields, and excludes db:\"-\" fields", func(ctx SpecContext) {
				c := &pgxmql.WhereClause{
					Condition: "company_json = 'ACME'",
					Model:     &TaggedUser{},
				}
				querySQL, queryArgs, err := c.RewriteQuery(ctx, nil, "SELECT * FROM users WHERE $1::void IS NULL", nil)
				Expect(err).NotTo(HaveOccurred())
				Expect(querySQL).To(ContainSubstring("company_db=$1"))
				Expect(queryArgs).To(Equal([]any{"ACME"}))

				bad := &pgxmql.WhereClause{
					Condition: "password = 'secret'",
					Model:     &TaggedUser{},
				}
				_, _, err = bad.RewriteQuery(ctx, nil, "SELECT * FROM users WHERE $1::void IS NULL", nil)
				Expect(err).To(HaveOccurred())
			})
		})

		When("mql.Parse fails", func() {
			It("wraps the underlying error rather than faking a PgError", func(ctx SpecContext) {
				clause.Condition = "unknown_col = 'x'"
				_, _, err := clause.RewriteQuery(ctx, nil, "SELECT * FROM users WHERE $1::void IS NULL", nil)
				Expect(err).To(HaveOccurred())
				Expect(errors.Unwrap(err)).NotTo(BeNil())
				var pgErr *pgconn.PgError
				Expect(errors.As(err, &pgErr)).To(BeFalse())
			})
		})

		When("the caller's args slice has spare capacity", func() {
			It("does not mutate the caller's backing array", func(ctx SpecContext) {
				backing := []any{"007", "sentinel", "untouched"}
				baseArgs := backing[:1]

				_, queryArgs, err := clause.RewriteQuery(ctx, nil, "SELECT * FROM users WHERE $1::void IS NULL AND id = $2", baseArgs)
				Expect(err).NotTo(HaveOccurred())
				Expect(queryArgs).To(HaveLen(3))
				Expect(backing).To(Equal([]any{"007", "sentinel", "untouched"}))
			})
		})
	})
})

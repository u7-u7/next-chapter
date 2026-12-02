package postgres

import (
	"errors"
	"gorm.io/gorm/clause"
)

// Shared native keyword expressions. Identifiers are fixed internal choices;
// query text always stays a bound parameter. Public SQL is unchanged.
func keywordMatch(query string) clause.Expr {
	return clause.Expr{SQL: "content ||| ?", Vars: []interface{}{query}}
}
func keywordScoreSelect(function, column string) (string, error) {
	if (function != "paradedb.score" && function != "pgsearch.score") || (column != "id" && column != "c.id") {
		return "", errors.New("unsupported keyword expression")
	}
	return function + "(" + column + ") as score", nil
}

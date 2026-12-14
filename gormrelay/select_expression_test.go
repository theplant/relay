package gormrelay

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// A Select with bind arguments is stored as an expression rather than columns,
// and AppendSelect dropped its columns there, so computed fields went missing.
func TestAppendSelectAfterSelectExpression(t *testing.T) {
	for name, tc := range map[string]struct {
		query func(tx *gorm.DB) *gorm.DB
		want  string
	}{
		"with bind argument": {
			query: func(tx *gorm.DB) *gorm.DB { return tx.Select("id, ? AS extra", 1) },
			want:  `SELECT id, 1 AS extra, (2) AS two FROM "test_models"`,
		},
		"distinct with bind argument": {
			query: func(tx *gorm.DB) *gorm.DB { return tx.Distinct("id, ? AS extra", 1) },
			want:  `SELECT DISTINCT id, 1 AS extra, (2) AS two FROM "test_models"`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			sql := db.ToSQL(func(tx *gorm.DB) *gorm.DB {
				return tc.query(tx).Scopes(AppendSelect(clause.Column{Name: "(2)", Raw: true, Alias: "two"})).Find(&testModel{})
			})
			assert.Equal(t, tc.want, sql)
		})
	}
}

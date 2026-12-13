package gormrelay

import (
	"reflect"

	"github.com/pkg/errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/schema"
)

func parseSchema(db *gorm.DB, model any) (*schema.Schema, error) {
	stmt := &gorm.Statement{DB: db}
	if err := stmt.Parse(model); err != nil {
		return nil, errors.Wrap(err, "failed to parse schema for model")
	}
	return stmt.Schema, nil
}

// If T is not a struct or struct pointer, we need to use db.Statement.Model to find or count
func shouldBasedOnModel[T any](db *gorm.DB) (bool, error) {
	if db.Statement.Model != nil {
		return true, nil
	}
	rt := reflect.TypeOf((*T)(nil)).Elem()
	if rt.Kind() == reflect.Struct || (rt.Kind() == reflect.Ptr && rt.Elem().Kind() == reflect.Struct) {
		return false, nil
	}
	return false, errors.New("invalid model type: db.Statement.Model is nil and T is not a struct or struct pointer")
}

func applyModel[T any](db *gorm.DB) *gorm.DB {
	var t T
	modelType := reflect.TypeOf(t)
	if modelType.Kind() == reflect.Ptr && reflect.ValueOf(t).IsNil() {
		t = reflect.New(modelType.Elem()).Interface().(T)
	}
	return db.Model(t)
}

// refuseOffset refuses an OFFSET on the caller's db: it would carry into every page
// query and into the COUNT, whose single row it would offset away. A scope of the
// caller runs only with the query, so the check is repeated then, in a scope that
// runs after the caller's: by then the only OFFSET allowed is want, relay's own.
func refuseOffset(db *gorm.DB, want int) (*gorm.DB, error) {
	if limitOffset(db) > 0 {
		return nil, errOffset
	}
	return db.Scopes(func(tx *gorm.DB) *gorm.DB {
		if limitOffset(tx) != want {
			_ = tx.AddError(errOffset)
		}
		return tx
	}), nil
}

var errOffset = errors.New("db must not carry an OFFSET; relay sets the page window itself")

func limitOffset(db *gorm.DB) int {
	if l, ok := db.Statement.Clauses[clause.Limit{}.Name()].Expression.(clause.Limit); ok {
		return l.Offset
	}
	return 0
}

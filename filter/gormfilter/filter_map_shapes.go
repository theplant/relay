package gormfilter

import "reflect"

// normalizeFilterMap copies a filter.Map into the shapes a JSON decode gives, which
// buildFilterExpr expects: server code naturally writes []string for In, []map[string]any
// for Or, or a nested filter.Map. Operand values are kept as they are, so a big integer
// stays exact; only an In or NotIn list is copied into a []any.
func normalizeFilterMap(v any) any {
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Map:
		if rv.Type().Key().Kind() != reflect.String {
			return v
		}
		out := make(map[string]any, rv.Len())
		for it := rv.MapRange(); it.Next(); {
			k, val := it.Key().String(), it.Value().Interface()
			switch k {
			case "In", "NotIn":
				out[k] = toAnySlice(val, func(item any) any { return item })
			case "Eq", "Neq", "Lt", "Lte", "Gt", "Gte", "IsNull", "Contains", "StartsWith", "EndsWith", "Fold":
				out[k] = val // an operand, such as an array column's []string, is not a filter
			default:
				out[k] = normalizeFilterMap(val)
			}
		}
		return out
	case reflect.Slice, reflect.Array: // items of And or Or
		return toAnySlice(v, normalizeFilterMap)
	}
	return v
}

// toAnySlice copies a slice or array into a []any, leaving anything else for
// buildFilterExpr to refuse. A nil slice becomes empty, which is refused, rather than
// nil, which would drop the condition.
func toAnySlice(v any, item func(any) any) any {
	rv := reflect.ValueOf(v)
	if (rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array) || rv.Type().Elem().Kind() == reflect.Uint8 {
		return v
	}
	out := make([]any, rv.Len())
	for i := range out {
		out[i] = item(rv.Index(i).Interface())
	}
	return out
}

package filter

import (
	"strings"
	"sync"

	"github.com/samber/lo"
)

// pascalKey spells an operator or logical key the way a typed filter does (Eq,
// NotIn, And, ...), so maps with camelCase or snake_case keys are checked the same
// way. It returns "" for any other key. It agrees with lo.PascalCase on those keys,
// but looks up a key of plain letters, the usual case, instead of running it: it runs
// on every key of every filter, and lo.PascalCase is regexp-based.
func pascalKey(k string) string {
	for i := 0; i < len(k); i++ {
		if c := k[i]; (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') {
			if name := lo.PascalCase(k); filterKeyNames[name] {
				return name
			}
			return ""
		}
	}
	return plainKeyNames()[k]
}

// filterKeyNames are the operator and logical key names.
var filterKeyNames = map[string]bool{
	"Eq": true, "Neq": true, "Lt": true, "Lte": true, "Gt": true, "Gte": true,
	"In": true, "NotIn": true, "IsNull": true, "Contains": true, "StartsWith": true,
	"EndsWith": true, "Fold": true, "And": true, "Or": true, "Not": true,
}

// plainKeyNames maps each letters-only spelling that lo.PascalCase turns into an
// operator or logical key name (in, IN, notIn, NotIN, ...) to that name.
var plainKeyNames = sync.OnceValue(func() map[string]string {
	m := map[string]string{}
	for name := range filterKeyNames {
		lower := strings.ToLower(name)
		for mask := 0; mask < 1<<len(lower); mask++ {
			b := []byte(lower)
			for i := range b {
				if mask&(1<<i) != 0 {
					b[i] -= 'a' - 'A'
				}
			}
			if v := string(b); lo.PascalCase(v) == name {
				m[v] = name
			}
		}
	}
	return m
})

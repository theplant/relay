package filter

import (
	"math/rand"
	"strings"
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var testKeyNames = []string{"Eq", "Neq", "Lt", "Lte", "Gt", "Gte", "In", "NotIn", "IsNull", "Contains", "StartsWith", "EndsWith", "Fold", "And", "Or", "Not"}

// slowKeyName is how pruneFilter named a key before: lo.PascalCase, which matters
// only when it is an operator or logical key.
func slowKeyName(k string) string {
	if name := lo.PascalCase(k); lo.Contains(testKeyNames, name) {
		return name
	}
	return ""
}

// Every case variant of every operator and logical key, plus snake_case and random
// keys, must get the same name from pascalKey as from lo.PascalCase.
func TestPascalKeyMatchesPascalCase(t *testing.T) {
	check := func(k string) {
		got := pascalKey(k)
		if !lo.Contains(testKeyNames, got) {
			got = ""
		}
		if want := slowKeyName(k); got != want {
			t.Fatalf("pascalKey(%q) = %q, want %q", k, got, want)
		}
	}
	for _, name := range testKeyNames {
		lower := strings.ToLower(name)
		for mask := 0; mask < 1<<len(lower); mask++ {
			b := []byte(lower)
			for i := range b {
				if mask&(1<<i) != 0 {
					b[i] -= 'a' - 'A'
				}
			}
			check(string(b))
		}
		check(lo.SnakeCase(name))
		check(strings.ToUpper(lo.SnakeCase(name)))
		check(lo.KebabCase(name))
	}
	for _, k := range []string{"", "id", "ID", "categoryId", "category_id", "name", "In1", "not in", "_in", "in_", "g_t"} {
		check(k)
	}
	r := rand.New(rand.NewSource(1))
	const alphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ_- 0123456789"
	for range 200000 {
		b := make([]byte, 1+r.Intn(10))
		for i := range b {
			b[i] = alphabet[r.Intn(len(alphabet))]
		}
		check(string(b))
	}
}

func TestPascalKeyDoesNotAllocateForPlainKeys(t *testing.T) {
	require.Equal(t, "NotIn", pascalKey("notIn"))
	allocs := testing.AllocsPerRun(100, func() {
		_ = pascalKey("notIn")
		_ = pascalKey("categoryId")
	})
	assert.Zero(t, allocs)
}

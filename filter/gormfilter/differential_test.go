package gormfilter_test

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/theplant/relay/filter"
	"github.com/theplant/relay/filter/gormfilter"
)

// Differential test: random filters run against PostgreSQL and against an in-memory
// evaluator that follows SQL's three-valued logic; the two must select the same rows.
// It is how the NOT-with-Or and the NULL-in-relationship bugs were found.

type FzOrg struct {
	ID   string `gorm:"primaryKey"`
	Name *string
}

type FzProfile struct {
	ID       string `gorm:"primaryKey"`
	FzItemID *string
	Bio      *string
}

type FzItem struct {
	ID      string `gorm:"primaryKey"`
	A       *int
	B       *string
	OrgID   *string
	Org     *FzOrg     `gorm:"foreignKey:OrgID"`
	Profile *FzProfile `gorm:"foreignKey:FzItemID"`
}

type FzOrgFilter struct {
	Not  *FzOrgFilter
	Or   []*FzOrgFilter
	Name *filter.String
}

type FzProfileFilter struct {
	Not *FzProfileFilter
	Or  []*FzProfileFilter
	Bio *filter.String
}

type FzItemFilter struct {
	Not     *FzItemFilter
	And     []*FzItemFilter
	Or      []*FzItemFilter
	A       *filter.Int
	B       *filter.String
	Org     *FzOrgFilter
	Profile *FzProfileFilter
}

type tv int

const (
	tF tv = iota
	tU
	tT
)

func tvNot(a tv) tv    { return 2 - a }
func tvAnd(a, b tv) tv { return min(a, b) }
func tvOr(a, b tv) tv  { return max(a, b) }
func tvOf(b bool) tv {
	if b {
		return tT
	}
	return tF
}

func evalInt(f *filter.Int, v *int) tv {
	r := tT
	cmp := func(p *int, fn func(a, b int) bool) {
		if p == nil {
			return
		}
		if v == nil {
			r = tvAnd(r, tU)
			return
		}
		r = tvAnd(r, tvOf(fn(*v, *p)))
	}
	cmp(f.Eq, func(a, b int) bool { return a == b })
	cmp(f.Neq, func(a, b int) bool { return a != b })
	cmp(f.Lt, func(a, b int) bool { return a < b })
	cmp(f.Lte, func(a, b int) bool { return a <= b })
	cmp(f.Gt, func(a, b int) bool { return a > b })
	cmp(f.Gte, func(a, b int) bool { return a >= b })
	if len(f.In) > 0 {
		if v == nil {
			r = tvAnd(r, tU)
		} else {
			r = tvAnd(r, tvOf(lo.Contains(f.In, *v)))
		}
	}
	if len(f.NotIn) > 0 {
		if v == nil {
			r = tvAnd(r, tU)
		} else {
			r = tvAnd(r, tvOf(!lo.Contains(f.NotIn, *v)))
		}
	}
	if f.IsNull != nil {
		r = tvAnd(r, tvOf((v == nil) == *f.IsNull))
	}
	return r
}

func evalStr(f *filter.String, v *string) tv {
	r := tT
	fold := func(s string) string {
		if f.Fold {
			return strings.ToLower(s)
		}
		return s
	}
	cmp := func(p *string, fn func(a, b string) bool) {
		if p == nil {
			return
		}
		if v == nil {
			r = tvAnd(r, tU)
			return
		}
		r = tvAnd(r, tvOf(fn(fold(*v), fold(*p))))
	}
	cmp(f.Eq, func(a, b string) bool { return a == b })
	cmp(f.Neq, func(a, b string) bool { return a != b })
	cmp(f.Lt, func(a, b string) bool { return a < b })
	cmp(f.Lte, func(a, b string) bool { return a <= b })
	cmp(f.Gt, func(a, b string) bool { return a > b })
	cmp(f.Gte, func(a, b string) bool { return a >= b })
	cmp(f.Contains, strings.Contains)
	cmp(f.StartsWith, strings.HasPrefix)
	cmp(f.EndsWith, strings.HasSuffix)
	in := func(list []string, neg bool) {
		if len(list) == 0 {
			return
		}
		if v == nil {
			r = tvAnd(r, tU)
			return
		}
		has := lo.Contains(lo.Map(list, func(s string, _ int) string { return fold(s) }), fold(*v))
		r = tvAnd(r, tvOf(has != neg))
	}
	in(f.In, false)
	in(f.NotIn, true)
	if f.IsNull != nil {
		r = tvAnd(r, tvOf((v == nil) == *f.IsNull))
	}
	return r
}

func evalProfile(f *FzProfileFilter, p *FzProfile) tv {
	r := tT
	if f.Bio != nil {
		r = tvAnd(r, evalStr(f.Bio, p.Bio))
	}
	if len(f.Or) > 0 {
		o := tF
		for _, s := range f.Or {
			o = tvOr(o, evalProfile(s, p))
		}
		r = tvAnd(r, o)
	}
	if f.Not != nil {
		r = tvAnd(r, tvNot(evalProfile(f.Not, p)))
	}
	return r
}

func evalOrg(f *FzOrgFilter, o *FzOrg) tv {
	r := tT
	if f.Name != nil {
		r = tvAnd(r, evalStr(f.Name, o.Name))
	}
	if f.Not != nil {
		r = tvAnd(r, tvNot(evalOrg(f.Not, o)))
	}
	if len(f.Or) > 0 {
		x := tF
		for _, s := range f.Or {
			x = tvOr(x, evalOrg(s, o))
		}
		r = tvAnd(r, x)
	}
	return r
}

type fzWorld struct {
	orgs     map[string]*FzOrg
	profiles map[string][]*FzProfile // by item id
}

func (w *fzWorld) eval(f *FzItemFilter, it *FzItem) tv {
	r := tT
	if f.A != nil {
		r = tvAnd(r, evalInt(f.A, it.A))
	}
	if f.B != nil {
		r = tvAnd(r, evalStr(f.B, it.B))
	}
	if f.Org != nil {
		// "the item's org exists and matches"
		ok := false
		if it.OrgID != nil {
			if o := w.orgs[*it.OrgID]; o != nil {
				ok = evalOrg(f.Org, o) == tT
			}
		}
		r = tvAnd(r, tvOf(ok))
	}
	if f.Profile != nil {
		ok := false
		for _, p := range w.profiles[it.ID] {
			if evalProfile(f.Profile, p) == tT {
				ok = true
			}
		}
		r = tvAnd(r, tvOf(ok))
	}
	for _, s := range f.And {
		r = tvAnd(r, w.eval(s, it))
	}
	if len(f.Or) > 0 {
		o := tF
		for _, s := range f.Or {
			o = tvOr(o, w.eval(s, it))
		}
		r = tvAnd(r, o)
	}
	if f.Not != nil {
		r = tvAnd(r, tvNot(w.eval(f.Not, it)))
	}
	return r
}

var fzStrs = []string{"a", "b", "A", "ab"}

func genStr(rnd *rand.Rand) *filter.String {
	f := &filter.String{Fold: rnd.Intn(3) == 0}
	s := func() *string { return lo.ToPtr(fzStrs[rnd.Intn(len(fzStrs))]) }
	n := 1 + rnd.Intn(2)
	for i := 0; i < n; i++ {
		switch rnd.Intn(12) {
		case 8, 9, 10, 11:
			// Ordering mixed case depends on the database collation; the folded
			// values are all lowercase ASCII, which every collation orders like Go.
			f.Fold = true
			p := []**string{&f.Lt, &f.Lte, &f.Gt, &f.Gte}[rnd.Intn(4)]
			*p = s()
		case 0:
			f.Eq = s()
		case 1:
			f.Neq = s()
		case 2:
			f.Contains = s()
		case 3:
			f.StartsWith = s()
		case 4:
			f.EndsWith = s()
		case 5:
			f.In = []string{*s(), *s()}
		case 6:
			f.NotIn = []string{*s(), *s()}
		case 7:
			f.IsNull = lo.ToPtr(rnd.Intn(2) == 0)
		}
	}
	return f
}

func genInt(rnd *rand.Rand) *filter.Int {
	f := &filter.Int{}
	v := func() *int { return lo.ToPtr(1 + rnd.Intn(3)) }
	n := 1 + rnd.Intn(2)
	for i := 0; i < n; i++ {
		switch rnd.Intn(9) {
		case 0:
			f.Eq = v()
		case 1:
			f.Neq = v()
		case 2:
			f.Lt = v()
		case 3:
			f.Lte = v()
		case 4:
			f.Gt = v()
		case 5:
			f.Gte = v()
		case 6:
			f.In = []int{*v(), *v()}
		case 7:
			f.NotIn = []int{*v(), *v()}
		case 8:
			f.IsNull = lo.ToPtr(rnd.Intn(2) == 0)
		}
	}
	return f
}

func genItem(rnd *rand.Rand, depth int) *FzItemFilter {
	f := &FzItemFilter{}
	for {
		if rnd.Intn(2) == 0 {
			f.A = genInt(rnd)
		}
		if rnd.Intn(2) == 0 {
			f.B = genStr(rnd)
		}
		if rnd.Intn(5) == 0 {
			f.Org = &FzOrgFilter{}
			switch rnd.Intn(3) {
			case 0:
				f.Org.Name = genStr(rnd)
			case 1:
				f.Org.Not = &FzOrgFilter{Name: genStr(rnd)}
			default:
				f.Org.Or = []*FzOrgFilter{{Name: genStr(rnd)}, {Not: &FzOrgFilter{Name: genStr(rnd)}}}
			}
		}
		if rnd.Intn(5) == 0 {
			switch rnd.Intn(3) {
			case 0:
				f.Profile = &FzProfileFilter{Bio: genStr(rnd)}
			case 1:
				f.Profile = &FzProfileFilter{Not: &FzProfileFilter{Bio: genStr(rnd)}}
			default:
				f.Profile = &FzProfileFilter{Or: []*FzProfileFilter{{Bio: genStr(rnd)}, {Bio: genStr(rnd)}}}
			}
		}
		if depth > 0 {
			if rnd.Intn(3) == 0 {
				f.Not = genItem(rnd, depth-1)
			}
			if rnd.Intn(3) == 0 {
				for i := 0; i < 1+rnd.Intn(3); i++ {
					f.And = append(f.And, genItem(rnd, depth-1))
				}
			}
			if rnd.Intn(3) == 0 {
				for i := 0; i < 1+rnd.Intn(3); i++ {
					f.Or = append(f.Or, genItem(rnd, depth-1))
				}
			}
		}
		if f.A != nil || f.B != nil || f.Org != nil || f.Profile != nil || f.Not != nil || len(f.And) > 0 || len(f.Or) > 0 {
			return f
		}
	}
}

// A relationship filter means "a related row exists and matches"; every other
// operator follows SQL, so a comparison with a NULL column is unknown.
func TestFilterMatchesReferenceEvaluator(t *testing.T) {
	old := db.Logger
	db.Logger = db.Logger.LogMode(logger.Silent)
	defer func() { db.Logger = old }()

	require.NoError(t, db.Migrator().DropTable(&FzProfile{}, &FzItem{}, &FzOrg{}))
	require.NoError(t, db.AutoMigrate(&FzOrg{}, &FzItem{}, &FzProfile{}))

	w := &fzWorld{orgs: map[string]*FzOrg{}, profiles: map[string][]*FzProfile{}}
	orgs := []*FzOrg{{ID: "o1", Name: lo.ToPtr("a")}, {ID: "o2", Name: nil}, {ID: "o3", Name: lo.ToPtr("B")}}
	require.NoError(t, db.Create(orgs).Error)
	for _, o := range orgs {
		w.orgs[o.ID] = o
	}
	var items []*FzItem
	var profiles []*FzProfile
	as := []*int{nil, lo.ToPtr(1), lo.ToPtr(2), lo.ToPtr(3)}
	bs := []*string{nil, lo.ToPtr("a"), lo.ToPtr("B"), lo.ToPtr("ab")}
	os_ := []*string{nil, lo.ToPtr("o1"), lo.ToPtr("o2"), lo.ToPtr("o3")}
	ps := []int{0, 1, 2} // none, bio "a", bio nil
	n := 0
	for _, a := range as {
		for _, b := range bs {
			for _, o := range os_ {
				for _, p := range ps {
					n++
					id := fmt.Sprintf("i%03d", n)
					items = append(items, &FzItem{ID: id, A: a, B: b, OrgID: o})
					switch p {
					case 1:
						profiles = append(profiles, &FzProfile{ID: "p" + id, FzItemID: lo.ToPtr(id), Bio: lo.ToPtr("a")})
					case 2:
						profiles = append(profiles, &FzProfile{ID: "p" + id, FzItemID: lo.ToPtr(id), Bio: nil})
					}
				}
			}
		}
	}
	// Profiles that belong to no item: their NULL foreign key must not leak into NOT IN.
	profiles = append(profiles,
		&FzProfile{ID: "orphan1", FzItemID: nil, Bio: lo.ToPtr("a")},
		&FzProfile{ID: "orphan2", FzItemID: nil, Bio: nil},
		&FzProfile{ID: "orphan3", FzItemID: nil, Bio: lo.ToPtr("B")},
	)
	require.NoError(t, db.Create(items).Error)
	require.NoError(t, db.Create(profiles).Error)
	for _, p := range profiles {
		if p.FzItemID != nil {
			w.profiles[*p.FzItemID] = append(w.profiles[*p.FzItemID], p)
		}
	}

	rnd := rand.New(rand.NewSource(42))
	for i := 0; i < 3000; i++ {
		f := genItem(rnd, 3)
		m, err := filter.ToMap(f, filter.WithComplexityLimits(nil))
		require.NoError(t, err)
		var got []string
		tx := db.Model(&FzItem{}).Where("fz_items.a IS NOT NULL").Scopes(gormfilter.Scope(m)).Where("fz_items.id <> ?", "i050").Order("id").Pluck("id", &got)
		require.NoError(t, tx.Error)
		var want []string
		for _, it := range items {
			// The query also carries a condition before and one after the filter.
			if it.A != nil && it.ID != "i050" && w.eval(f, it) == tT {
				want = append(want, it.ID)
			}
		}
		if !slices.Equal(got, want) {
			b, _ := json.Marshal(m)
			sql := db.ToSQL(func(tx *gorm.DB) *gorm.DB {
				return tx.Model(&FzItem{}).Scopes(gormfilter.Scope(m)).Find(&[]*FzItem{})
			})
			require.Failf(t, "filter selects the wrong rows", "got %d rows, want %d\nfilter=%s\nsql=%s", len(got), len(want), b, sql)
		}
	}
}

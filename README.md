# relay

`relay` is a comprehensive Go library for implementing Relay-style pagination with advanced features. Beyond supporting both keyset-based and offset-based pagination strategies, it provides powerful filtering capabilities, computed fields for database-level calculations, seamless gRPC/Protocol Buffers integration, and flexible cursor encryption options. Whether you're building REST APIs or gRPC services, `relay` helps you implement efficient, type-safe pagination with minimal boilerplate.

## Features

- **Supports keyset-based and offset-based pagination**: You can freely choose high-performance keyset pagination based on multiple indexed columns, or use offset pagination.
- **Optional cursor encoding**: Encrypt cursors with `GCM(AES)`, or only encode them with `Base64` (readable by anyone; see [Cursor Encryption](#cursor-encryption)).
- **Flexible query strategies**: Optionally skip the `TotalCount` query to improve performance, especially in large datasets. It runs a `COUNT(*)` over the whole filtered set on every request unless skipped, and relay cannot tell whether your client shows a total, so endpoints that do not display one should set `relay.WithSkip(ctx, relay.Skip{TotalCount: true})`.
- **Non-generic support**: Even without using Go generics, you can paginate using the `any` type for flexible use cases.
- **Computed fields**: Add database-level calculated fields using SQL expressions for sorting and pagination.
- **Powerful filtering**: Type-safe filtering with support for comparison operators, string matching, logical combinations, and relationship filtering.
- **gRPC/Protocol Buffers integration**: Built-in utilities for parsing proto messages, including enums, order fields, filters, and pagination requests.

## Usage

### Basic Usage

```go
p := relay.New(
    cursor.Base64(func(ctx context.Context, req *relay.ApplyCursorsRequest) (*relay.ApplyCursorsResponse[*User], error) {
        // Offset-based pagination
        // return gormrelay.NewOffsetAdapter[*User](db)(ctx, req)

        // Keyset-based pagination
        return gormrelay.NewKeysetAdapter[*User](db)(ctx, req)
    }),
    // defaultLimit / maxLimit
    relay.EnsureLimits[*User](10, 100),
    // Append primary sorting fields, if any are unspecified
    relay.EnsurePrimaryOrderBy[*User](
        relay.Order{Field: "ID", Direction: relay.OrderDirectionAsc},
        relay.Order{Field: "Version", Direction: relay.OrderDirectionAsc},
    ),
)

conn, err := p.Paginate(
    context.Background(),
    // relay.WithSkip(context.Background(), relay.Skip{
    //     Edges:      true,
    //     Nodes:      true,
    //     PageInfo:   true,
    //     TotalCount: true,
    // }),

    // Query first 10 records
    &relay.PaginateRequest[*User]{
        First: lo.ToPtr(10),
    }
)
```

### Cursor Encryption

Wrap the adapter with `cursor.Base64` to encode cursors, or with `cursor.GCM` to encrypt them.

> [!WARNING]
> **`cursor.Base64` does not hide anything.** A keyset cursor carries the values of the row's order-by fields, and anyone can decode it. If a client can choose to order by a field it must not see, it can read that field from the cursor. Use `cursor.GCM` for such APIs, or only let clients order by an allowlist (a proto enum, for example) of fields they may see.

```go
// Encode cursors with Base64
cursor.Base64(gormrelay.NewOffsetAdapter[*User](db))

// Encrypt cursors with GCM(AES)
gcm, err := cursor.NewGCM(encryptionKey)
require.NoError(t, err)
cursor.GCM(gcm)(gormrelay.NewKeysetAdapter[*User](db))
```

### Non-Generic Usage

If you do not use generics, you can create a paginator with the `any` type and combine it with the `db.Model` method:

```go
p := relay.New(
    func(ctx context.Context, req *relay.ApplyCursorsRequest) (*relay.ApplyCursorsResponse[any], error) {
        // Since this is a generic function (T: any), we must call db.Model(x)
        return gormrelay.NewKeysetAdapter[any](db.Model(&User{}))(ctx, req)
    },
    relay.EnsureLimits[any](10, 100),
    relay.EnsurePrimaryOrderBy[any](relay.Order{Field: "ID", Direction: relay.OrderDirectionAsc}),
)
conn, err := p.Paginate(context.Background(), &relay.PaginateRequest[any]{
    First: lo.ToPtr(10), // query first 10 records
})
```

## Computed Fields

`relay` supports computed fields, allowing you to add SQL expressions calculated at the database level and use them for sorting and pagination.

### Basic Usage

```go
import (
    "github.com/theplant/relay/gormrelay"
)

p := relay.New(
    gormrelay.NewKeysetAdapter[*User](
        db,
        gormrelay.WithComputed(&gormrelay.Computed[*User]{
            Columns: gormrelay.NewComputedColumns(map[string]string{
                "Priority": "CASE WHEN status = 'premium' THEN 1 WHEN status = 'vip' THEN 2 ELSE 3 END",
            }),
            Scanner: gormrelay.NewComputedScanner[*User],
        }),
    ),
    relay.EnsureLimits[*User](10, 100),
    relay.EnsurePrimaryOrderBy[*User](
        relay.Order{Field: "ID", Direction: relay.OrderDirectionAsc},
    ),
)

// Use computed field in ordering
conn, err := p.Paginate(context.Background(), &relay.PaginateRequest[*User]{
    First: lo.ToPtr(10),
    OrderBy: []relay.Order{
        {Field: "Priority", Direction: relay.OrderDirectionAsc}, // Sort by computed field
        {Field: "ID", Direction: relay.OrderDirectionAsc},
    },
})
```

### Key Components

**NewComputedColumns**

Helper function to create computed column definitions from SQL expressions:

```go
gormrelay.NewComputedColumns(map[string]string{
    "FieldName": "SQL expression",
})
```

**NewComputedScanner**

Standard scanner function that handles result scanning and wrapping. This is the recommended implementation for most use cases:

```go
gormrelay.NewComputedScanner[*User]
```

**Custom Scanner**

For custom types or complex scenarios, implement your own Scanner function:

```go
type Shop struct {
    ID       int
    Name     string
    Priority int `gorm:"-"` // Computed field, not stored in DB
}

gormrelay.WithComputed(&gormrelay.Computed[*Shop]{
    Columns: gormrelay.NewComputedColumns(map[string]string{
        "Priority": "CASE WHEN name = 'premium' THEN 1 ELSE 2 END",
    }),
    Scanner: func(db *gorm.DB) (*gormrelay.ComputedScanner[*Shop], error) {
        shops := []*Shop{}
        return &gormrelay.ComputedScanner[*Shop]{
            Destination: &shops,
            Transform: func(computedResults []map[string]any) []cursor.Node[*Shop] {
                return lo.Map(shops, func(s *Shop, i int) cursor.Node[*Shop] {
                    // Populate computed field
                    s.Priority = int(computedResults[i]["Priority"].(int32))
                    return gormrelay.NewComputedNode(s, computedResults[i])
                })
            },
        }, nil
    },
})
```

### Complex Example

```go
p := relay.New(
    gormrelay.NewKeysetAdapter[*User](
        db,
        gormrelay.WithComputed(&gormrelay.Computed[*User]{
            Columns: gormrelay.NewComputedColumns(map[string]string{
                "Score": "(points * 10 + bonus)",
                "Rank":  "CASE WHEN score > 100 THEN 'A' WHEN score > 50 THEN 'B' ELSE 'C' END",
            }),
            Scanner: gormrelay.NewComputedScanner[*User],
        }),
    ),
    relay.EnsureLimits[*User](10, 100),
    relay.EnsurePrimaryOrderBy[*User](
        relay.Order{Field: "ID", Direction: relay.OrderDirectionAsc},
    ),
)

// Multi-level sorting with computed fields
conn, err := p.Paginate(context.Background(), &relay.PaginateRequest[*User]{
    First: lo.ToPtr(10),
    OrderBy: []relay.Order{
        {Field: "Rank", Direction: relay.OrderDirectionAsc},
        {Field: "Score", Direction: relay.OrderDirectionDesc},
        {Field: "ID", Direction: relay.OrderDirectionAsc},
    },
})
```

### Notes

- Computed fields are calculated by the database, ensuring consistency and performance
- The computed values are automatically included in cursor serialization for pagination
- Field names in `NewComputedColumns` are converted to SQL aliases using `ComputedFieldToColumnAlias`
- Both keyset and offset pagination support computed fields

For more details on computed fields design and common questions, see [FAQ: Computed Fields](FAQ_COMPUTED.md).

## Filter Support

`relay` provides powerful type-safe filtering capabilities through the `filter` and `gormfilter` packages.

### Basic Filtering

```go
import (
    "github.com/theplant/relay/filter"
    "github.com/theplant/relay/filter/gormfilter"
)

type UserFilter struct {
    Name *filter.String
    Age  *filter.Int
}

db.Scopes(
    gormfilter.Scope(&UserFilter{
        Name: &filter.String{
            Contains: lo.ToPtr("john"),
            Fold:     true, // case-insensitive
        },
        Age: &filter.Int{
            Gte: lo.ToPtr(18),
        },
    }),
).Find(&users)
```

### Supported Operators

The filter package provides the following types and operators:

**String** (`filter.String` / `filter.ID`)

- `Eq`, `Neq`: Equal / Not equal
- `Lt`, `Lte`, `Gt`, `Gte`: Less than, Less than or equal, Greater than, Greater than or equal
- `In`, `NotIn`: In / Not in array
- `Contains`, `StartsWith`, `EndsWith`: Literal substring / prefix / suffix match (`%` and `_` in the value are not wildcards)
- `Fold`: Case-insensitive comparison (works with all string operators)
- `IsNull`: Null check

**Numeric** (`filter.Int` / `filter.Float`)

- `Eq`, `Neq`, `Lt`, `Lte`, `Gt`, `Gte`: Comparison operators
- `In`, `NotIn`: In / Not in array
- `IsNull`: Null check

**Boolean** (`filter.Boolean`)

- `Eq`, `Neq`: Equal / Not equal
- `IsNull`: Null check

**Time** (`filter.Time`)

- `Eq`, `Neq`, `Lt`, `Lte`, `Gt`, `Gte`: Time comparison
- `In`, `NotIn`: In / Not in array
- `IsNull`: Null check

### Accepted Inputs and Limits

`gormfilter.Scope` accepts a typed filter struct, or a `filter.Map` built by `filter.ToMap` or `protofilter.ToMap`. It refuses a plain `map[string]any`, because a map decoded from a client can name any column of the model, including ones the API never returns. Convert with `filter.Map(m)` only when the server built every key of `m` itself.

`filter.ToMap` and `protofilter.ToMap` check a filter against `filter.DefaultLimits` (depth, field count, logical operators, OR branches, and the length of a list operand such as `In`: 100 values by default). A limit left at zero in your own `ComplexityLimits` is not enforced. Pass `WithComplexityLimits(...)` to change the limits, or `nil` to turn the check off. `gormfilter.Scope` checks a typed filter you hand it the same way. A server that builds a long `In` or a wide `Or` itself passes `gormfilter.WithComplexityLimits(nil)` (or its own limits) to `Scope`.

Without `relay.EnsureLimits`, a paginator returns `relay.DefaultLimit` (10) items when neither `first` nor `last` is given, and caps either at `relay.DefaultMaxLimit` (100).

An empty `In` or `Or` is an error, and so is a field filter left with no operator; a nil list next to another operator is silently dropped. See [A nil `In` or `Or` is not "none of these"](#a-nil-in-or-or-is-not-none-of-these) before you build a filter in server code.

The `*gorm.DB` you hand to relay must not end in a top-level `Or`. GORM writes `Where(a).Or(b)` followed by more conditions as `a OR b AND ...`, so the filter and the cursor would only apply to `b`. Group it instead: `db.Where(db.Where(a).Or(b))`.

### A nil `In` or `Or` is not "none of these"

> [!WARNING]
> **Never use the filter to restrict what a caller may see.** relay refuses every empty list it can recognise, but a nil `In` is the same Go value as an `In` nobody wrote, and one case below still slips through and returns every row.

A filter is a struct in which every operator is a field, so "I want an `In` here" can only be said with a non-nil `In`. This is what relay does with a list:

| What you pass                                                | What relay does                |
| ------------------------------------------------------------ | ------------------------------ |
| `In` / `Or` with values                                      | filters by them                |
| `In` / `Or` empty but not nil (`[]T{}`)                      | **error**                      |
| nil `In` as the only operator: `ID: &filter.ID{In: nil}`     | **error**: the field filter has no operators |
| the same over the wire: `id: { in: [] }` arrives as `id: {}` | **error**, for the same reason |
| nil `In` next to another operator: `{In: nil, Gt: 5}`        | ⚠️ `In` is dropped, `Gt` still applies |
| the field filter itself left nil                             | no filtering on that field     |
| an empty item in `And` / `Or`: `Or: [{}, {...}]`             | **error**: an empty item is true for every row, and dropping it would widen a `Not` around it |
| anything left empty once unset parts are removed: `{NotIn: []}`, `Not: {And: []}` | **error**, for the same reason |

The wire case matters because Protobuf encodes an empty `repeated` field and an unset one identically: a service that sends `In: []string{}` to another service has sent no `In` at all. What does arrive is the message around it, and a field filter with nothing in it is refused rather than dropped.

Two things produce a nil list without anyone meaning to: `var ids []string` with nothing appended, and any empty list that crossed the wire.

A restriction the server must enforce belongs in a `Where` on the `db`, where nothing has to be recognised: GORM writes a nil or an empty list as `IN (NULL)`, which matches no row.

```go
ids := idsThisCallerMaySee(ctx) // may be nil or empty

// Leaks when ids is nil: In is dropped, and the caller's own condition is all that is left.
db.Scopes(gormfilter.Scope(&UserFilter{ID: &filter.ID{In: ids, Neq: &self}})).Find(&users)

// Safe: zero rows when ids is nil or empty.
db.Where("id IN ?", ids).Scopes(gormfilter.Scope(clientFilter)).Find(&users)
```

`filter.Transform` checks its output too, because a hook can rename or skip keys. A field filter a hook leaves empty (for example, after moving its condition to a sibling key) is dropped; an `And` / `Or` item, a `Not`, or the whole filter left with no condition is an error.

When the restriction has to travel in a request to another service and you cannot reach its `db`, send it as the only operator of its field filter, so that an empty list is refused on the other side, or check the list yourself and do not send the request.

### NULL Handling

Operators follow SQL: a comparison with a NULL column is neither true nor false, so `Neq`, `NotIn` and a `Not` around a comparison all leave rows with a NULL in that column out. Use `IsNull` to select them.

A relationship filter is different: it means "a related row exists and matches", which is always true or false. `Not: {Company: {...}}` therefore includes rows that have no company.

Keyset pagination can order by a nullable column. NULL rows come where the database puts them (after every value on PostgreSQL, before every value on MySQL and SQLite). Only a field whose Go type can hold NULL (a pointer, `sql.NullString` and the like) and that is not tagged `not null` gets the extra `OR column IS NULL` in its cursor condition; a plain `string` or `time.Time` field keeps a bare comparison.

> [!WARNING]
> **Ordering by a column that holds NULL through a plain `string`, `int` or `time.Time` field loses those rows without an error.** GORM reads the NULL as `""` (or `0`, or the zero time), the cursor carries that value, and the next page asks for `name > ''`, which no NULL row satisfies. relay cannot tell a NULL from the zero value at that point. If a column you let callers order by can be NULL, give its field a pointer or `sql.Null*` type, or make the column `NOT NULL`.

### Database Support

relay is tested against PostgreSQL. `Contains`, `StartsWith` and `EndsWith` behave the same on PostgreSQL, MySQL and SQLite: they match literally, and are case-sensitive unless `Fold` is set. On SQLite they use `GLOB` and on MySQL a binary comparison, because both databases' `LIKE` ignores case by default.

On MySQL, `Eq`, `Neq`, `In` and `NotIn` still follow the column's collation, which ignores case by default; use a case-sensitive collation (such as `utf8mb4_bin`) on columns that need exact comparison.

### Logical Combinations

Filters support `And`, `Or`, and `Not` logical operators:

```go
type UserFilter struct {
    And  []*UserFilter
    Or   []*UserFilter
    Not  *UserFilter
    Name *filter.String
    Age  *filter.Int
}

// Complex filter example
db.Scopes(
    gormfilter.Scope(&UserFilter{
        Or: []*UserFilter{
            {
                Name: &filter.String{
                    StartsWith: lo.ToPtr("J"),
                    Fold:       true,
                },
            },
            {
                Age: &filter.Int{
                    Gt: lo.ToPtr(30),
                },
            },
        },
    }),
).Find(&users)
```

### Relationship Filtering

The filter supports filtering by `BelongsTo/HasOne` relationships with multi-level nesting. Only relationships joined on a single column can be filtered; one with a composite key is refused.

```go
type CountryFilter struct {
    Code *filter.String
    Name *filter.String
}

type CompanyFilter struct {
    Name    *filter.String
    Country *CountryFilter  // BelongsTo relationship
}

type UserFilter struct {
    Age     *filter.Int
    Company *CompanyFilter  // BelongsTo relationship
}

// Filter users by company's country
db.Scopes(
    gormfilter.Scope(&UserFilter{
        Age: &filter.Int{
            Gte: lo.ToPtr(21),
        },
        Company: &CompanyFilter{
            Name: &filter.String{
                Contains: lo.ToPtr("Tech"),
            },
            Country: &CountryFilter{
                Code: &filter.String{
                    Eq: lo.ToPtr("US"),
                },
                Name: &filter.String{
                    Eq: lo.ToPtr("United States"),
                },
            },
        },
    }),
).Find(&users)
```

### Combining with Paginator

Filter and paginator can work together seamlessly:

```go
import (
    "github.com/theplant/relay"
    "github.com/theplant/relay/cursor"
    "github.com/theplant/relay/filter"
    "github.com/theplant/relay/filter/gormfilter"
    "github.com/theplant/relay/gormrelay"
)

type UserFilter struct {
    Name    *filter.String
    Age     *filter.Int
    Company *CompanyFilter
}

// Create paginator with filter
p := relay.New(
    cursor.Base64(func(ctx context.Context, req *relay.ApplyCursorsRequest) (*relay.ApplyCursorsResponse[*User], error) {
        return gormrelay.NewKeysetAdapter[*User](
            db.WithContext(ctx).Scopes(gormfilter.Scope(&UserFilter{
                Age: &filter.Int{
                    Gte: lo.ToPtr(18),
                },
                Company: &CompanyFilter{
                    Name: &filter.String{
                        Contains: lo.ToPtr("Tech"),
                        Fold:     true,
                    },
                },
            })),
        )(ctx, req)
    }),
    relay.EnsureLimits[*User](10, 100),
    relay.EnsurePrimaryOrderBy[*User](
        relay.Order{Field: "ID", Direction: relay.OrderDirectionAsc},
    ),
)

conn, err := p.Paginate(context.Background(), &relay.PaginateRequest[*User]{
    First: lo.ToPtr(10),
})
```

### Filter Options

**Disable Relationship Filtering:**

```go
db.Scopes(
    gormfilter.Scope(
        userFilter,
        gormfilter.WithDisableBelongsTo(),
        gormfilter.WithDisableHasOne(),
        // gormfilter.WithDisableRelationships(), // disable all relationships
    ),
).Find(&users)
```

**Custom Field Column Mapping:**

Use `WithFieldColumnHook` to customize how filter fields map to database columns. This is useful for filtering on computed expressions or JSON fields:

```go
// Filter on JSON field: WHERE "snapshot"->>'name' = 'Product A'
snapshotHook := func(next gormfilter.FieldColumnFunc) gormfilter.FieldColumnFunc {
    return func(input *gormfilter.FieldColumnInput) (*gormfilter.FieldColumnOutput, error) {
        if input.FieldName == "SnapshotName" {
            var column any = clause.Column{Name: `"snapshot"->>'name'`, Raw: true}
            if input.Fold {
                column = clause.Expr{SQL: "LOWER(?)", Vars: []any{column}}
            }
            return &gormfilter.FieldColumnOutput{Column: column}, nil
        }
        return next(input)
    }
}

db.Scopes(gormfilter.Scope(
    productFilter,
    gormfilter.WithFieldColumnHook(snapshotHook),
)).Find(&products)
```

### Performance Considerations

Relationship filters use `IN` subqueries, which are generally efficient for most use cases. Performance depends on:

- Database indexes on foreign keys
- Size of result sets
- Query complexity

For detailed performance analysis comparing `IN` subqueries with `JOIN` approaches, see `filter/gormfilter/perf/perf_test.go`.

## gRPC Integration

`relay` provides seamless integration with gRPC/Protocol Buffers, including utilities for parsing proto enums, order fields, filters, and pagination requests.

> [!WARNING]
> An empty `In` or `Or` does not survive the wire: the receiver sees the list as unset. It is refused only when that leaves its field filter with no operator at all. See [A nil `In` or `Or` is not "none of these"](#a-nil-in-or-or-is-not-none-of-these).

### Protocol Buffers Definition

For a complete example of proto definitions with pagination, ordering, and filtering support, see:

- Buf configuration: [`protorelay/testdata/buf.yaml`](protorelay/testdata/buf.yaml)
- Buf generation config: [`protorelay/testdata/buf.gen.yaml`](protorelay/testdata/buf.gen.yaml)
- Proto definitions: [`protorelay/testdata/proto/testdata/v1/product.proto`](protorelay/testdata/proto/testdata/v1/product.proto)
- Relay pagination types: [`protorelay/proto/relay/v1/relay.proto`](protorelay/proto/relay/v1/relay.proto)

### Proto Filter Field Alignment

Proto-generated Go code capitalizes acronyms differently than Go conventions. For example, proto generates `CategoryId` but Go style requires `CategoryID`. Use `WithSmartPascalCase` to automatically handle common acronyms (ID, URL, HTTP, etc.) according to Go conventions:

```go
import (
    "github.com/theplant/relay/filter"
    "github.com/theplant/relay/filter/protofilter"
)

type Product struct {
    Name       string
    CategoryID string  // Go convention: ID in uppercase
}

// Use smart PascalCase conversion for proper acronym handling
filterMap, err := protofilter.ToMap(
    protoFilter,
    protofilter.WithTransformHook(
        filter.WithSmartPascalCase(),
    ),
)
// Proto generates "CategoryId" → Converts to "CategoryID"
```

Order fields work the same way. By default `protorelay.ParseOrderBy` turns `PRODUCT_ORDER_FIELD_CATEGORY_ID` into `CategoryId`; a model that follows Go naming passes the same conversion:

```go
orderBy, err := protorelay.ParseOrderBy(req.OrderBy, defaultOrderBy,
    protorelay.WithOrderFieldName(filter.SmartPascalCase),
)
```

`filter.SmartPascalCase` upper-cases only the initialisms in `filter.Initialisms` (ID, URL, API...). For a name it does not cover, pass your own function.

### Implementation Example

For a complete implementation of a gRPC service using `relay`, refer to the `ProductService.ListProducts` method:

- Implementation: [`protorelay/proto_test.go` (ProductService.ListProducts)](protorelay/proto_test.go)

This example demonstrates:

- Parsing proto order fields with `protorelay.ParseOrderBy`
- Parsing proto filters with `protofilter.ToMap` and `filter.WithSmartPascalCase`
- Creating a paginator with Base64-encoded cursors
- Converting between proto and internal types with `protorelay.ParsePagination`
- Building gRPC responses from pagination results

## Reference

- [FAQ: Computed Fields](FAQ_COMPUTED.md) - Detailed guide on computed fields design and common questions
- [GraphQL Connections](https://relay.dev/graphql/connections.htm) - Relay-style pagination specification

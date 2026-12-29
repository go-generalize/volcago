# volcago

volcago reads a Go struct and generates a Cloud Firestore repository for it: CRUD, transactions, search, unique
constraints and optimistic locking.

[日本語ドキュメント](./docs/ja.md)

- [Installation](#installation)
- [Usage](#usage)
- [Arguments](#arguments)
- [Struct tags](#struct-tags)
- [Meta fields](#meta-fields)
- [Unique constraint](#unique-constraint)
- [Search](#search)
- [Aggregation](#aggregation)
- [Vector search](#vector-search)
- [Strict update](#strict-update)
- [Middleware](#middleware)
- [Examples](#examples)

## Installation
Download the binary from the [releases](https://github.com/go-generalize/volcago/releases) (recommended), or use
`go install`:
```console
$ go install github.com/go-generalize/volcago/cmd/volcago@latest
```

`go install` needs Go 1.26 or later. With an older Go, use the release binary or `@v1.12.0`.

## Usage
Write a struct with a `go:generate` directive.
```go
package model

import (
	"time"
)

//go:generate volcago Task

type Task struct {
	ID      string          `firestore:"-"           firestore_key:"auto"`
	Title   string          `firestore:"title"       unique:""`
	Desc    string          `firestore:"description" indexer:"prefix,suffix,like,equal"`
	Done    bool            `firestore:"done"        indexer:"equal"`
	Count   int             `firestore:"count"`
	Created time.Time       `firestore:"created"`
	Indexes map[string]bool `firestore:"indexes"`
}
```

Run `go generate`. The repository is written to `task_gen.go`, with the files that the models of the package share.
```console
$ go generate
```

Use the generated repository.
```go
taskRepo := model.NewTaskRepository(client) // client is a *firestore.Client

id, err := taskRepo.Insert(ctx, &model.Task{Title: "first", Desc: "Hello, World!"})
if err != nil {
	// error handling
}

task, err := taskRepo.Get(ctx, id)
if err != nil {
	// error handling
}

task.Done = true
if err := taskRepo.Update(ctx, task); err != nil {
	// error handling
}
```

The methods with the suffix `WithTx` do the same in a transaction, and those with `Multi` take several documents.

## Arguments
The arguments go before the name of the struct, as in `//go:generate volcago -sub-collection Task`: arguments after the
name are ignored.

| Argument | Description |
|---|---|
| `-c <name>` | Collection name. The default is the name of the struct. |
| `-o <directory>` | Directory to write the code in. The default is the current directory. |
| `-p <name>` | Package name of the code. The default is the package of the struct. |
| `-sub-collection` | Generate the repository of a subcollection. |
| `-disable-meta` | Do not use the [meta fields](#meta-fields) of the struct. |
| `-unique-collection <name>` | [Collection of the unique records](#collection-of-the-records) of the model. The default is `Unique`. |
| `-json-colliding-fields` | Keep the fields whose JSON name another field also has, such as two fields tagged `json:"-"`. Without it, all but one of them are left out of the update parameters and the labels. |
| `-aggregation` | Generate the [aggregation](#aggregation) methods. |
| `-vector-search` | Generate the [vector search](#vector-search) methods. |
| `-mockgen <path>` | Path of `mockgen`, for the `go:generate` directive of the mock in the generated code. |
| `-mock-output <path>` | File that this directive writes the mock to. |
| `-v` | Print the version. |

## Struct tags

| Tag | Description |
|---|---|
| `firestore:"name"` | Name of the field in Firestore, as in the Firestore SDK. |
| `firestore_key:""` | The document ID. One field must have it, of the type `string` and with `firestore:"-"`. With `firestore_key:"auto"`, the ID is generated. |
| `unique:""` | The value must be [unique](#unique-constraint). The type must be `string`. |
| `unique_scope:"parent"` | The value must be unique only [within the parent document](#unique-within-a-parent-document). |
| `indexer:"..."` | [Text search](#text-search) of the field: `prefix`, `suffix`, `like` and `equal`, or `p`, `s`, `l` and `e`, separated by commas. |

## Meta fields
A struct that has all of the following fields, usually by embedding a struct like this one, gets optimistic locking and
soft deletion. A struct with only some of them is refused. Add the argument `-disable-meta` to use none of this.
```go
type Meta struct {
	CreatedAt time.Time
	CreatedBy string
	UpdatedAt time.Time
	UpdatedBy string
	DeletedAt *time.Time
	DeletedBy string
	Version   int
}
```
- volcago sets `CreatedAt`, `UpdatedAt` and `Version`. An `Update` of a document whose stored `Version` is newer returns
`ErrVersionConflict`.
- `Delete` deletes the document unless it gets `DeleteOption{Mode: DeleteModeSoft}`, which sets `DeletedAt` instead.
Unless `IncludeSoftDeleted` is set, `Get` then returns `ErrAlreadyDeleted`, and a search with a search param leaves the
document out.
- `CreatedBy`, `UpdatedBy` and `DeletedBy` are yours to set.

## Unique constraint
Tag a field with `unique` when its value must not be used twice, such as a phone number or an email address. An `Insert`
or `Update` with a value that another document has returns `ErrUniqueConstraint`. volcago also generates a method to get
a document by the value, such as `GetByTitle`.

volcago keeps a record of each value in another collection, so write such documents only with the repository.
When one transaction updates the same document more than once, a value that it sets in between can stay taken, and
changing the value to a new one twice makes the commit fail.

### Collection of the records
The records are stored in the collection `Unique`. The argument `-unique-collection` stores those of one model
elsewhere, so models of one package may use different collections.
- Do not give it the collection of a model: the records would then be read with its documents.
- The existing records are not moved when you add, change or remove the argument, and volcago has no way to move them.
Do not change it for a model that already has data unless you move the records yourself.
- Records of models whose collections have the same name, such as models of other packages or subcollections, have the
same document IDs for the same value. Do not let such models share a collection of records unless they should share
their unique values.

### Unique within a parent document
In a subcollection, a value is unique among the documents of every parent.
Add the tag `unique_scope:"parent"` to make it unique only among the documents of the same parent document.
It needs the argument `-sub-collection`, and a field of the struct itself or of an embedded one.
```go
//go:generate volcago -sub-collection Member

type Member struct {
	ID    string `firestore:"-"     firestore_key:"auto"`
	Email string `firestore:"email" unique:"" unique_scope:"parent"`
}
```
The record of such a value has the path of the collection, with the parent, in `Collection`.
A `Before` middleware must not change the parent document of the repository: the call then returns an error and leaves the
document as it is. As with any error of a `Before` middleware, the records are already changed then, unless the call is in
a transaction.

Adding the tag to a model that already has data, or removing it, changes the document IDs of the records, and volcago does
not move them:
- A document has no record under the new ID until it is updated with `Update`, so a duplicate of its value is not found
until then. Update every document once.
- The records under the old IDs stay, and their values stay taken if you change the tag back. When you added the tag, delete
those whose `Data` is the Go name of the field and whose `Collection` is the name of the collection alone; when you
removed it, those whose `Collection` is the path with the parent. The records of the other fields are still in use.
- Before you remove the tag, make the values unique among all parents. Otherwise, documents with the same value share one
record, and the value is free again when one of them is deleted.

## Search
`SearchByParam` finds documents by the fields of the struct and returns them a page at a time.
```go
param := &model.TaskSearchParam{
	Done:        model.NewQueryChainer().Equal(true),
	CursorLimit: 5,
	// CursorKey: paging.NextCursorKey of the page before
}

tasks, paging, err := taskRepo.SearchByParam(ctx, param)
if err != nil {
	// error handling
}
// paging.NextCursorKey is empty on the last page
```

The conditions of a field are chained, and `Asc` and `Desc` order by it.
```go
param := &model.TaskSearchParam{
	Count: model.NewQueryChainer().GreaterThan(3).LessThan(8).Desc(),
}
```

### Text search
With a field `Indexes` of the type `map[string]bool`, the fields tagged `indexer` can be searched by n-gram with
_**[xim](https://github.com/go-utils/xim)**_. The tag of the field must have the kind of search that you use.

| `indexer` | Search | Filter type |
|---|---|---|
| `like` | Partial match | `FilterTypeAddBiunigrams` |
| `prefix` | Prefix match | `FilterTypeAddPrefix` |
| `suffix` | Suffix match | `FilterTypeAddSuffix` |
| `equal` | Exact match | `FilterTypeAdd`, or `FilterTypeAddSomething` for a field that is not a string |

```go
// Finds a task whose Desc is "Hello, World!"
param := &model.TaskSearchParam{
	Desc: model.NewQueryChainer().Filters("o, Wor", model.FilterTypeAddBiunigrams),
}

tasks, err := taskRepo.Search(ctx, param, nil)
if err != nil {
	// error handling
}
```

_**xim**_ uses only unigrams and bigrams, so the result can have noise: a search for `京都` also finds `東京都`.

### Query builder
`Search` also takes a query of the Firestore SDK, which the generated query builder can make.
```go
query, err := model.NewQueryBuilder(taskRepo.GetCollection()).
	GreaterThan("count", 3).
	LessThan("count", 8).
	Query()
if err != nil {
	// error handling
}

tasks, err := taskRepo.Search(ctx, nil, query)
if err != nil {
	// error handling
}
```

## Aggregation
Add the argument `-aggregation` to generate `CountByParam`, `SumByParam` and `AvgByParam`, and their versions in a
transaction, which aggregate the documents that a search param finds without reading them.
```go
param := &model.TaskSearchParam{
	Done: model.NewQueryChainer().Equal(true),
}

count, err := taskRepo.CountByParam(ctx, param)
if err != nil {
	// error handling
}
sum, err := taskRepo.SumByParam(ctx, param, "count")
if err != nil {
	// error handling
}
```

The generated code needs `cloud.google.com/go/firestore` v1.17.0 or later. The methods are added to the interface of the
repository, so mocks and other implementations need them too.

**Fields**
- `SumByParam` and `AvgByParam` take the Firestore name of a field of a number type, such as `int`, `float64` or
`time.Duration`, or a pointer to one.
- They do not take:
  - fields of `uint` and `uint64`, which the Firestore SDK does not store
  - fields with a dot in their Firestore name or in that of a struct around them, as the dot would be read as a separator
of the path
  - fields that share their Firestore name with another field
  - fields that the search param has no field for, such as one of two fields of a nested struct that share a JSON name
- A model with an embedded struct that has a name or `-` in its `firestore` tag is refused: the Firestore SDK stores the
fields of that struct under the name, or not at all, but volcago reads them as fields of the model.

**Search param**
- `CursorKey`, `CursorLimit` and the other cursor fields are ignored, but the orders and the cursors of the query
chainers apply as they do to `SearchByParam`.
- The methods return an error where `SearchByParam` would leave a filter out or read another path:
  - a nil param
  - a filter that the query cannot apply, such as a value of a type that the query chainer does not take, a cursor
without an order or an index filter without a token
  - a filter on a map field inside a struct, on a field with a dot in its Firestore name or on a field that the SDK
stores at another name
  - a filter by document ID in a collection group
  - a `DeletedAt` with such a name when the soft-deleted documents are to be left out

**Results**
- A sum is a `float64`, exact up to 2^53.
- When Firestore runs the aggregation, `AvgByParam` returns nil when no document has a number in the field.
- In a transaction, call them before its writes: after the writes they do not fail but do not see them.
- They read the latest data, also with a client that reads at a time set by `WithReadOptions`: the Firestore SDK sends
no read time with an aggregation query.

**Differences from the emulator**

Firestore can refuse an aggregation that the emulator runs, so run them against Firestore before relying on them, such
as before adding a number field to a collection in use.
- The emulator does not check indexes. A sum or an average can need an index that the search with the same param does not.
- Firestore in Standard edition returns an error for a sum or an average of a field that no document has.

## Vector search
Add the argument `-vector-search` to generate `FindNearestByParam` and its version in a transaction, which return the
documents that a search param finds by the distance of their vector in a field to a vector, the nearest first.
```go
// Embedding firestore.Vector32 `firestore:"embedding"`
docs, err := taskRepo.FindNearestByParam(ctx, &model.TaskSearchParam{
	Done: model.NewQueryChainer().Equal(false),
}, &model.TaskNearestParam{
	Field:   "embedding",
	Vector:  []float32{0.1, 0.2, 0.3},
	Limit:   10,
	Measure: firestore.DistanceMeasureCosine,
})
if err != nil {
	// error handling
}
```

The generated code needs `cloud.google.com/go/firestore` v1.23.0 or later, which runs a vector search in a transaction.
The methods are added to the interface of the repository, so mocks and other implementations need them too.

**Model**
- The model needs a field of `firestore.Vector32` or `firestore.Vector64`, or a pointer to one. The Firestore SDK stores
a `[]float32` or a type defined on a vector, such as `type Embedding firestore.Vector32`, as an array, which the search
does not find.
- Write the vectors as `firestore.Vector32` or `firestore.Vector64`. With the argument, `StrictUpdate` returns an error
for another value of a vector field, such as a slice, which the field could no longer read.
- Do not change the type of a field that holds arrays to a vector in place: the Firestore SDK does not read an array into
a vector, so every read of a document that still has one fails. Write the vectors to a new field, fill it for the
existing documents and search by it.
- A vector in a nested struct is not taken, as the emulator finds none of them. Neither are the fields that `SumByParam`
does not take for its other reasons.
- As with `-aggregation`, a model with an embedded struct that has a name or `-` in its `firestore` tag is refused.

**Nearest param**
- `Field`: the Firestore name of the field.
- `Vector`: a `[]float32`, `[]float64`, `firestore.Vector32` or `firestore.Vector64` of 1 to 2048 finite numbers. A
document whose vector has another dimension is not found, without an error.
- `Limit`: the most documents to return, 1 to 1000.
- `Measure`: the distance measure.
- `DistanceThreshold`: optional. With Euclidean and Cosine the documents farther than it are left out, and with
DotProduct those with a smaller dot product.

**Search param**
- It filters the documents before the nearest are taken. The soft-deleted documents are left out unless
`IncludeSoftDeleted` is set.
- It takes no order, no cursor, no filter of a vector field and none of `CursorKey`, `CursorLimit`, `CursorBefore` and
`CursorExclusive`: Firestore orders the documents by the distance.
- With `Indexes`, it takes no index filter: an index filter queries a field of `Indexes` for each token, which would need
a composite index for each value. A search without one filters by one fixed token.
- The methods return an error for the other filters that the aggregations refuse, and for a nil param.

**Indexes**

The emulator does not check indexes, so run the search against Firestore before relying on it. Firestore needs:
- a vector index of the field with the dimension of the query vector. A query of a dimension without its index fails;
with it, the documents whose vectors have another dimension are left out.
- a composite one with the fields that the search param filters by, including `DeletedAt` unless `IncludeSoftDeleted` is
set.

**Transactions and collection groups**
- In a transaction, call it before its writes.
- A repository of a collection group keeps no client, so take the transaction from the `RunTransaction` of the client.
- In a collection group, as with `SearchByParam`, a document is returned with its ID only, which documents under
different parents can share. Keep what tells the parent in a field of the model, or search under the parent.

## Strict update
`StrictUpdate` updates only the fields that you set, and takes the values of the Firestore SDK such as
`firestore.Increment`. Fields tagged `unique` cannot be updated with it.
```go
param := &model.TaskUpdateParam{
	Done:    false,
	Created: firestore.ServerTimestamp,
	Count:   firestore.Increment(1),
}
if err := taskRepo.StrictUpdate(ctx, id, param); err != nil {
	// error handling
}
```

## Middleware
`NewTaskRepository` takes values of `TaskRepositoryMiddleware`, whose methods are called before each insert, update and
delete. A value that also implements `TaskRepositoryAfterMiddleware` is called after the write succeeded, for example to
send the data to a search engine. `StrictUpdate` calls neither, and the `WithTx` methods call only the `Before` ones. The
comments of the generated interfaces describe the details.

## Examples
[Generated code example](./examples)

## License
- Under the [MIT License](./LICENSE)
- Copyright (C) 2021 go-generalize

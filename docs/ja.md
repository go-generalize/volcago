# volcago

Go の struct から、Cloud Firestore のリポジトリを自動生成する。CRUD、トランザクション、検索、ユニーク制約、楽観的排他制御に対応する。

[English](../README.md)

- [インストール](#インストール)
- [使用方法](#使用方法)
- [引数](#引数)
- [struct のタグ](#struct-のタグ)
- [Meta フィールド](#meta-フィールド)
- [ユニーク制約](#ユニーク制約)
- [検索](#検索)
- [集計](#集計)
- [ベクトル検索](#ベクトル検索)
- [厳格な更新](#厳格な更新)
- [ミドルウェア](#ミドルウェア)
- [サンプル](#サンプル)

## インストール
[リリース](https://github.com/go-generalize/volcago/releases)のバイナリを使うことをおすすめする。`go install` でも入れられる。
```console
$ go install github.com/go-generalize/volcago/cmd/volcago@latest
```

`go install` には Go 1.26 以降が必要。それより古い Go では、リリースのバイナリか `@v1.12.0` を使う。

## 使用方法
struct に `go:generate` のディレクティブを書く。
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

`go generate` を実行すると、`task_gen.go` にリポジトリが生成される。パッケージ内のモデルが共有するファイルも一緒に生成される。
```console
$ go generate
```

生成されたリポジトリを使う。
```go
taskRepo := model.NewTaskRepository(client) // client は *firestore.Client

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

末尾が `WithTx` のメソッドは同じことをトランザクションの中で行い、`Multi` が付くメソッドは複数のドキュメントを扱う。

## 引数
引数は `//go:generate volcago -sub-collection Task` のように struct 名の前に書く。struct 名より後ろの引数は無視される。

| 引数 | 説明 |
|---|---|
| `-c <名前>` | コレクション名。省略すると struct 名になる。 |
| `-o <ディレクトリ>` | コードの出力先。省略すると今のディレクトリになる。 |
| `-p <名前>` | 生成するコードのパッケージ名。省略すると struct のパッケージになる。 |
| `-sub-collection` | サブコレクションのリポジトリを生成する。 |
| `-disable-meta` | struct の [Meta フィールド](#meta-フィールド)を使わない。 |
| `-unique-collection <名前>` | そのモデルの[ユニーク制約の記録を保存するコレクション](#記録のコレクション)。省略すると `Unique` になる。 |
| `-json-colliding-fields` | `json:"-"` を付けた2つのフィールドのように、JSON 名が他のフィールドと重なるフィールドも生成する。付けないと、1つを除いて更新パラメータとラベルから外れる。 |
| `-aggregation` | [集計](#集計)のメソッドを生成する。 |
| `-vector-search` | [ベクトル検索](#ベクトル検索)のメソッドを生成する。 |
| `-mockgen <パス>` | `mockgen` のパス。生成されるコードに入る、モック用の `go:generate` ディレクティブで使う。 |
| `-mock-output <パス>` | そのディレクティブがモックを書き出すファイル。 |
| `-v` | バージョンを表示する。 |

## struct のタグ

| タグ | 説明 |
|---|---|
| `firestore:"name"` | Firestore でのフィールド名。Firestore SDK と同じ。 |
| `firestore_key:""` | ドキュメント ID。1つのフィールドに必ず付ける。型は `string` で、`firestore:"-"` も必要。`firestore_key:"auto"` とすると ID が自動生成される。 |
| `unique:""` | 値を[一意](#ユニーク制約)にする。型は `string` に限る。 |
| `unique_scope:"parent"` | [同じ親ドキュメントの中だけ](#親ドキュメントごとのユニーク制約)で一意にする。 |
| `indexer:"..."` | [テキスト検索](#テキスト検索)の対象にする。`prefix`・`suffix`・`like`・`equal`(または `p`・`s`・`l`・`e`)をカンマ区切りで書く。 |

## Meta フィールド
次のフィールドをすべて持つ struct では、楽観的排他制御と論理削除が使える。ふつうは、次のような struct を埋め込む。一部のフィールドしかない struct はエラーになる。使わない場合は、引数 `-disable-meta` を付ける。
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
- `CreatedAt`・`UpdatedAt`・`Version` は volcago が設定する。保存済みの `Version` のほうが新しいドキュメントを `Update` すると、`ErrVersionConflict` が返る。
- `Delete` はドキュメントを物理削除する。`DeleteOption{Mode: DeleteModeSoft}` を渡すと、代わりに `DeletedAt` を設定する。`IncludeSoftDeleted` を指定しない限り、論理削除したドキュメントの `Get` は `ErrAlreadyDeleted` を返し、検索パラメータによる検索の結果にも入らない。
- `CreatedBy`・`UpdatedBy`・`DeletedBy` は利用者が設定する。

## ユニーク制約
電話番号やメールアドレスのように、重複を許したくないフィールドに `unique` タグを付ける。他のドキュメントが使っている値で `Insert` や `Update` をすると、`ErrUniqueConstraint` が返る。`GetByTitle` のように、その値でドキュメントを取得するメソッドも生成される。

volcago は値ごとの記録を別のコレクションに保存する。そのため、こうしたドキュメントは必ずリポジトリを通して書き込むこと。  
1つのトランザクションで同じドキュメントを2回以上更新すると、途中で設定した値が使用中のまま残ることがある。新しい値への変更を2回行うと、コミットが失敗する。

### 記録のコレクション
記録は `Unique` コレクションに保存される。引数 `-unique-collection` を付けると、そのモデルの記録だけを別のコレクションに保存する。同じパッケージのモデルごとに、異なるコレクションを指定できる。
- モデルのコレクションと同じ名前は指定しないこと。記録がそのモデルのドキュメントと一緒に読まれてしまう。
- この引数を追加・変更・削除しても既存の記録は移行されず、volcago には移行する手段もない。既にデータがあるモデルでは、自分で記録を移す場合を除き、この引数を変えないこと。
- コレクション名が同じモデル(別パッケージのモデルやサブコレクションなど)の記録は、同じ値に対して同じドキュメント ID になる。ユニークな値を共有させたい場合を除き、そうしたモデルで記録のコレクションを共有しないこと。

### 親ドキュメントごとのユニーク制約
サブコレクションでは、親が違うドキュメント同士でも同じ値は重複になる。  
`unique_scope:"parent"` というタグを足すと、同じ親ドキュメントの中だけで一意になる。  
引数 `-sub-collection` が必要で、struct 自身か、埋め込んだ struct のフィールドに付けられる。
```go
//go:generate volcago -sub-collection Member

type Member struct {
	ID    string `firestore:"-"     firestore_key:"auto"`
	Email string `firestore:"email" unique:"" unique_scope:"parent"`
}
```
この制約の記録では、`Collection` に親を含むコレクションのパスが入る。  
`Before` のミドルウェアでリポジトリの親ドキュメントを変えてはいけない。変えるとエラーになり、ドキュメントは変わらない。  
ただし、`Before` のミドルウェアがエラーを返したときと同じく、トランザクションの外では制約の記録だけが先に書き換わっている。

すでにデータがあるモデルでこのタグを足す・外すと、記録のドキュメントIDが変わる。volcago は記録を移行しない。
- 既存のドキュメントは、`Update` で更新するまで新しいIDの記録がなく、値の重複が見つからない。すべてのドキュメントを一度ずつ更新する。
- 古いIDの記録は残り、タグを元に戻すと使用済みの値として扱われる。タグを足したときは、`Data` がそのフィールドのGoの名前で、`Collection` がコレクション名だけの記録を消す。外したときは、`Collection` が親を含むパスの記録を消す。ほかのフィールドの記録は使用中なので消さない。
- タグを外す前に、すべての親をまたいで値を一意にする。重複が残っていると、同じ値のドキュメントが1つの記録を共有し、片方を削除した時点で制約が外れる。

## 検索
`SearchByParam` は、struct のフィールドを条件にドキュメントを探し、1ページずつ返す。
```go
param := &model.TaskSearchParam{
	Done:        model.NewQueryChainer().Equal(true),
	CursorLimit: 5,
	// CursorKey: 前のページの paging.NextCursorKey
}

tasks, paging, err := taskRepo.SearchByParam(ctx, param)
if err != nil {
	// error handling
}
// 最後のページでは paging.NextCursorKey が空になる
```

1つのフィールドの条件はつなげて書ける。`Asc` と `Desc` で、そのフィールドの順に並べる。
```go
param := &model.TaskSearchParam{
	Count: model.NewQueryChainer().GreaterThan(3).LessThan(8).Desc(),
}
```

### テキスト検索
`map[string]bool` 型の `Indexes` というフィールドがあると、`indexer` タグを付けたフィールドを _**[xim](https://github.com/go-utils/xim)**_ による n-gram で検索できる。使う検索の種類を、フィールドのタグに書いておく必要がある。

| `indexer` | 検索 | フィルターの種類 |
|---|---|---|
| `like` | 部分一致 | `FilterTypeAddBiunigrams` |
| `prefix` | 接頭辞一致 | `FilterTypeAddPrefix` |
| `suffix` | 接尾辞一致 | `FilterTypeAddSuffix` |
| `equal` | 完全一致 | `FilterTypeAdd`。文字列以外のフィールドでは `FilterTypeAddSomething` |

```go
// Desc が "Hello, World!" の Task が見つかる
param := &model.TaskSearchParam{
	Desc: model.NewQueryChainer().Filters("o, Wor", model.FilterTypeAddBiunigrams),
}

tasks, err := taskRepo.Search(ctx, param, nil)
if err != nil {
	// error handling
}
```

_**xim**_ は Unigram と Bigram しか使わないため、ノイズが入りやすい(例: 「京都」で検索すると「東京都」も見つかる)。

### クエリビルダー
`Search` には Firestore SDK のクエリも渡せる。クエリは、生成されるクエリビルダーで作れる。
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

## 集計
引数 `-aggregation` を付けると、`CountByParam`・`SumByParam`・`AvgByParam` と、それぞれのトランザクション版を生成する。検索パラメータに合うドキュメントを、読み込まずに集計する。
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

生成されるコードには `cloud.google.com/go/firestore` v1.17.0 以降が必要。メソッドはリポジトリの interface に追加されるので、モックなど他の実装にも必要になる。

**対象のフィールド**
- `SumByParam` と `AvgByParam` には、`int`・`float64`・`time.Duration` のような数値型か、そのポインタのフィールドの Firestore 名を渡す。
- 次のフィールドは指定できない。
  - `uint` と `uint64` のフィールド。Firestore SDK が保存できない。
  - 自身か、それを囲む struct の Firestore 名にドットを含むフィールド。ドットがパスの区切りとして読まれる。
  - Firestore 名が他のフィールドと重なるフィールド。
  - 検索パラメータに対応するフィールドがないもの。入れ子の struct で JSON 名が重なる2つのフィールドの片方など。
- `firestore` タグに名前か `-` を付けた埋め込み struct を持つモデルは、エラーになる。Firestore SDK はその struct のフィールドをその名前の下に保存するか、まったく保存しないが、volcago はモデル自身のフィールドとして読むため。

**検索パラメータ**
- `CursorKey` や `CursorLimit` などのカーソル用のフィールドは無視される。クエリチェーナーの並び順とカーソルは、`SearchByParam` と同じく効く。
- `SearchByParam` なら条件を外したり別のパスを読んだりする次の場合に、エラーを返す。
  - パラメータが nil
  - クエリに適用できない条件。クエリチェーナーが受け付けない型の値、並び順のないカーソル、トークンのないインデックスフィルターなど
  - struct の中の map、Firestore 名にドットを含むフィールド、SDK が別の名前で保存するフィールドへの条件
  - コレクショングループでの、ドキュメント ID による条件
  - 論理削除したドキュメントを除くときに、`DeletedAt` がそのような名前になっている

**結果**
- 合計は `float64` で、2^53 まで正確。
- Firestore で集計した場合、フィールドに数値を持つドキュメントがなければ `AvgByParam` は nil を返す。
- トランザクションでは、書き込みの前に呼ぶ。書き込みの後に呼んでも失敗しないが、その書き込みは結果に入らない。
- `WithReadOptions` で読み取り時刻を設定したクライアントでも、最新のデータを読む。Firestore SDK が集計クエリに読み取り時刻を付けないため。

**エミュレータとの違い**

エミュレータで動く集計を Firestore が拒否することがある。使用中のコレクションに数値のフィールドを足す前などに、Firestore で動かして確かめること。
- エミュレータはインデックスを確認しない。合計と平均には、同じパラメータの検索では不要なインデックスが必要になることがある。
- Standard エディションの Firestore は、どのドキュメントにもないフィールドの合計や平均にエラーを返す。

## ベクトル検索
引数 `-vector-search` を付けると、`FindNearestByParam` とそのトランザクション版を生成する。検索パラメータに合うドキュメントを、フィールドのベクトルと指定したベクトルとの距離が近い順に返す。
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

生成されるコードには、トランザクションでベクトル検索ができる `cloud.google.com/go/firestore` v1.23.0 以降が必要。メソッドはリポジトリの interface に追加されるので、モックなど他の実装にも必要になる。

**モデル**
- `firestore.Vector32` か `firestore.Vector64`、またはそのポインタのフィールドが必要。`[]float32` や、`type Embedding firestore.Vector32` のようにベクトルから定義した型は、Firestore SDK が配列として保存するため、検索で見つからない。
- ベクトルは `firestore.Vector32` か `firestore.Vector64` で書き込む。この引数を付けると、ベクトルのフィールドにスライスなど他の値を渡した `StrictUpdate` はエラーを返す。書き込むと、そのフィールドを読めなくなるため。
- 配列が入っているフィールドの型を、そのままベクトルに変えないこと。Firestore SDK は配列をベクトルに読み込めず、配列が残っているドキュメントの読み取りがすべて失敗する。新しいフィールドにベクトルを書き、既存のドキュメントにも値を入れてから、そのフィールドで検索する。
- 入れ子の struct の中のベクトルは指定できない。エミュレータが1件も見つけられないため。`SumByParam` がその他の理由で受け付けないフィールドも指定できない。
- `-aggregation` と同じく、`firestore` タグに名前か `-` を付けた埋め込み struct を持つモデルは、エラーになる。

**ベクトルの指定(`TaskNearestParam`)**
- `Field`: フィールドの Firestore 名。
- `Vector`: 1〜2048 個の有限の数値からなる `[]float32`・`[]float64`・`firestore.Vector32`・`firestore.Vector64`。次元が違うベクトルのドキュメントは、エラーにならずに結果から外れる。
- `Limit`: 返すドキュメントの最大数。1〜1000。
- `Measure`: 距離の種類。
- `DistanceThreshold`: 省略できる。Euclidean と Cosine ではこれより遠いドキュメントを、DotProduct ではこれより内積が小さいドキュメントを除く。

**検索パラメータ**
- 近いものを選ぶ前に、ドキュメントを絞り込む。論理削除したドキュメントは、`IncludeSoftDeleted` を指定しない限り除く。
- 並び順、カーソル、ベクトルのフィールドへの条件、`CursorKey`・`CursorLimit`・`CursorBefore`・`CursorExclusive` は指定できない。Firestore が距離の順に並べるため。
- `Indexes` があるモデルでも、インデックスフィルターは指定できない。トークンごとに `Indexes` のフィールドを検索するため、値ごとに複合インデックスが必要になる。インデックスフィルターのない検索では、固定のトークン1つで絞り込む。
- 集計がエラーにするその他の条件と、nil のパラメータもエラーになる。

**インデックス**

エミュレータはインデックスを確認しないので、Firestore で動かして確かめること。Firestore には次のインデックスが必要。
- 検索するベクトルと同じ次元の、フィールドのベクトルインデックス。その次元のインデックスがなければ検索は失敗する。あれば、次元の違うベクトルのドキュメントが結果から外れる。
- 検索パラメータで絞り込むフィールドとの複合インデックス。`IncludeSoftDeleted` を指定しない場合は `DeletedAt` も含める。

**トランザクションとコレクショングループ**
- トランザクションでは、書き込みの前に呼ぶ。
- コレクショングループのリポジトリはクライアントを持たないので、クライアントの `RunTransaction` でトランザクションを始める。
- コレクショングループでは、`SearchByParam` と同じく、返るドキュメントから分かるのは ID だけになる。親が違うドキュメントは同じ ID を持てるので、親が分かる値をモデルのフィールドに持たせるか、親の下で検索する。

## 厳格な更新
`StrictUpdate` は、設定したフィールドだけを更新する。`firestore.Increment` など、Firestore SDK の値も渡せる。`unique` タグを付けたフィールドは更新できない。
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

## ミドルウェア
`NewTaskRepository` には `TaskRepositoryMiddleware` を実装した値を渡せる。そのメソッドは、挿入・更新・削除の前に呼ばれる。`TaskRepositoryAfterMiddleware` も実装すると、書き込みが成功した後にも呼ばれるので、検索エンジンへの送信などに使える。`StrictUpdate` はどちらも呼ばず、`WithTx` のメソッドは `Before` だけを呼ぶ。詳しくは、生成される interface のコメントに書いてある。

## サンプル
[生成されるコード例](../examples)

## ライセンス
- Under the [MIT License](../LICENSE)
- Copyright (C) 2021 go-generalize

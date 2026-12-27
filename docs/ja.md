# volcago

Cloud Firestoreで利用されるコードを自動生成する。

# インストール
リリースからバイナリを落としてきて使用する事をオススメする。  
go installでも可能↓
```console
$ go install github.com/go-generalize/volcago/cmd/volcago@latest
```

`go install` には Go 1.26 以降が必要。それより古い Go ではリリースのバイナリか `@v1.12.0` を使う。

# 使用方法

```go
package task

import (
	"time"
)

//go:generate volcago Task

type Task struct {
	ID      string          `firestore:"-"           firestore_key:""`
	Desc    string          `firestore:"description" indexer:"suffix,like" unique:""`
	Done    bool            `firestore:"done"        indexer:"equal"`
	Count   int             `firestore:"count"`
	Created time.Time       `firestore:"created"`
	Indexes map[string]bool `firestore:"indexes"`
}
```
`//go:generate` から始まる行を書くことでfirestore向けのモデルを自動生成するようになる。  

SubCollectionで利用される場合は `-sub-collection` という引数を追加する。  

`json:"-"` を付けた2つのフィールドのように、JSON名が他のフィールドと重なるフィールドは、1つを除いて更新パラメータとラベルから外れる。  
`-json-colliding-fields` という引数を追加すると、これらも生成する。  

`unique` 制約の記録は `Unique` コレクションに保存される。  
`-unique-collection` という引数にコレクション名を続けると、そのモデルの記録を別のコレクションに保存する。  
他の引数と同じく、`//go:generate volcago -unique-collection TaskRecords Task` のようにモデル名の前に書く。モデル名より後ろの引数は無視される。  
この名前はそのモデルだけに効くので、同じパッケージのモデルごとに異なるコレクションを指定できる。  
モデルのコレクションと同じ名前は指定しないこと。記録がそのモデルの文書と一緒に読まれてしまう。  

この引数を追加・変更・削除しても既存の記録は移行されず、volcago には移行する手段も無い。  
既にデータがあるモデルでは、自分で記録を移す場合を除き、この引数を変えないこと。  
コレクション名が同じモデル(別パッケージのモデルやサブコレクションなど)の記録は、同じ値に対して同じドキュメントIDになる。  
ユニークな値を共有させたい場合を除き、そうしたモデルで記録のコレクションを共有しないこと。  

Meta情報(CreatedAtや楽観排他ロックで使用するVersionなど)を併用したい場合は  
`-disable-meta` を引数で渡すことで無効化できる。  

Meta構造体のフォーマットは↓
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

また、structの中で一つの要素は必ず `firestore_key:""` を持った要素が必要となっている。  
この要素の型は `string` である必要がある。  
`firestore_key:"auto"` とすることによりIDが自動生成される。  

この状態で`go generate` を実行すると接尾辞が `_gen.go` のファイルにモデルが生成される。
```commandline
$ go generate
```

## ユニーク制約
`unique` というタグがあるとUniqueという別コレクションにユニーク制約用のドキュメントが生成される。  
電話番号やメールアドレスなど重複を許容したくない場合に使用する。  
この要素の型は `string` である必要がある。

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

## 検索の多様性
`Indexes`(map[string]bool型) というフィールドがあると _**[xim](https://github.com/go-utils/xim)**_ を使用したn-gram検索ができるようになる  
対応している検索は、接頭辞/接尾辞/部分一致/完全一致(タグ: prefix/suffix/like/equal)  
_**xim**_ ではUnigram/Bigramしか採用していないため、ノイズが発生しやすい(例: 東京都が京都で検索するとヒットするなど)

### 検索クエリ
Task.Desc = "Hello, World!".
- 部分一致検索
```go
param := &model.TaskSearchParam{
	Desc: model.NewQueryChainer().Filters("o, Wor", model.FilterTypeAddBiunigrams),
}

tasks, err := taskRepo.Search(ctx, param, nil)
if err != nil {
	// error handling
}
```

- 接頭辞一致検索
```go
param := &model.TaskSearchParam{
	Desc: model.NewQueryChainer().Filters("Hell", model.FilterTypeAddPrefix),
}

tasks, err := taskRepo.Search(ctx, param, nil)
if err != nil {
	// error handling
}
```

- 接尾辞一致検索
```go
param := &model.TaskSearchParam{
	Desc: model.NewQueryChainer().Filters("orld!", model.FilterTypeAddSuffix),
}

tasks, err := taskRepo.Search(ctx, param, nil)
if err != nil {
	// error handling
}
```

- 完全一致検索
```go
chainer := model.NewQueryChainer
param := &model.TaskSearchParam{
	Desc: chainer().Filters("Hello, World!", model.FilterTypeAdd),
	Done: chainer().Filters(true, model.FilterTypeAddSomething), // 文字列以外の時はAddSomethingを使用する
}

tasks, err := taskRepo.Search(ctx, param, nil)
if err != nil {
	// error handling
}
```

### クエリビルダー
`query_builder_gen.go` というクエリビルダー用のコードも生成される。  

```go
qb := model.NewQueryBuilder(taskRepo.GetCollection())
qb.GreaterThan("count", 3)
qb.LessThan("count", 8)

tasks, err := taskRepo.Search(ctx, nil, qb.Query())
if err != nil {
	// error handling
}
```

### 厳格な更新
StrictUpdateという関数を使用する。  
これを使用することにより、firestore.Incrementなども使用することができる。  
ユニーク制約するフィールドは利用できない。
```go
param := &model.TaskUpdateParam{
	Done:    false,
	Created: firestore.ServerTimestamp,
	Count:   firestore.Increment(1),
}
if err = taskRepo.StrictUpdate(ctx, id, param); err != nil {
	// error handling
}
```

## サンプル
[生成されるコード例](../examples)

## ライセンス
- Under the [MIT License](../LICENSE)
- Copyright (C) 2021 go-generalize

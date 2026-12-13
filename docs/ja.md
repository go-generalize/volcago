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
この名前はそのモデルだけに効くので、同じパッケージのモデルごとに異なるコレクションを指定できる。  
モデルのコレクションと同じ名前は指定しないこと。記録がそのモデルの文書と一緒に読まれてしまう。  

この引数を追加・変更・削除しても、既存の記録は移行されないため、切り替えの間はユニーク制約が効かない。  
既にデータがあるモデルでは、書き込みを止め、新しいコレクションにあるそのモデルの記録を、今使っているコレクションの記録と一致させる。  
記録は同じドキュメントIDでコピーし、今使っているコレクションに無いそのモデルの記録(以前の切り替えの後に解放された値など)は削除する。  
そのモデルの記録とは `Collection` がそのモデルのコレクションであるもので、他のモデルの記録には触れない。  
ただし `Collection` でモデルを区別できるのは、同じコレクション名を持つモデル(別パッケージのモデルや同名のサブコレクションなど)が他に無いときだけ。  
ある場合は、それらをまとめて移すか、そのコレクションに残るモデルの記録を残すこと。  
すべての書き手が新しい生成コードになってから書き込みを再開する。元に戻すときも同じ。  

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

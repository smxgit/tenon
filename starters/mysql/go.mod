module github.com/smxgit/tenon/starters/mysql

go 1.27

require (
	github.com/go-sql-driver/mysql v1.11.0
	github.com/smxgit/tenon v0.5.0
)

require filippo.io/edwards25519 v1.2.0 // indirect

replace github.com/smxgit/tenon => ../..

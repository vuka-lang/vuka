module example.com/vukaboard

go 1.27

require (
	github.com/vuka-lang/vuka/embed/laravel/v2 v2.0.0
	github.com/vuka-lang/vuka/embed/v2 v2.0.0
	go.laravel.com v0.2.0
)

replace (
	github.com/vuka-lang/vuka/embed/laravel/v2 => ../
	github.com/vuka-lang/vuka/embed/v2 => ../../
)

// A Laravel-style Go app with .vuka.html live pages installed as a
// package: the app's router owns every route, the app's session auth is
// the pages' ctx.user, and the pages' injected fields come from the app's
// own services — there is no embed.Provide anywhere in this program.
//
//	cp .env.example .env    # generates nothing; set APP_KEY once (see the file)
//	go run .                # http://localhost:8000
package main

import (
	"context"
	"strconv"
	"sync"

	"example.com/vukaboard/resources"
	vukalaravel "github.com/vuka-lang/vuka/embed/laravel/v2"
	"github.com/vuka-lang/vuka/embed/v2"
	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// --- the app's own pieces: a user, its provider, a service -------------

type User struct {
	ID       int
	Name     string
	Email    string
	Password string
	Remember string
}

type Users struct{ byID map[string]*User }

func (u Users) Find(ctx context.Context, id string) (*User, error) { return u.byID[id], nil }
func (u Users) FindForLogin(ctx context.Context, login string) (*User, error) {
	for _, x := range u.byID {
		if x.Email == login {
			return x, nil
		}
	}
	return nil, nil
}
func (u Users) UpdatePassword(ctx context.Context, x *User, hash string) error {
	x.Password = hash
	return nil
}
func (u Users) UpdateRememberToken(ctx context.Context, x *User, token string) error {
	x.Remember = token
	return nil
}

// OrderStore is an app service, which pages receive by declaring a field.
type OrderStore struct {
	mu     sync.Mutex
	orders map[int]string
}

func (s *OrderStore) Get(id int) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.orders[id]
}

// Services is the app's service container value (laravel.ServicesOf).
type Services struct {
	Store *OrderStore
}

func main() {
	users := Users{byID: map[string]*User{"7": {ID: 7, Name: "ada", Email: "ada@example.test"}}}

	vuka := vukalaravel.New[User](vukalaravel.Config[User]{
		// the pages are embedded (resources/pages.go, from vuka:install);
		// the directory on disk wins while it exists, so a markup save
		// reloads in APP_DEBUG
		Pages:    resources.Pages,
		Options:  []embed.Option{embed.Dir("resources/pages")},
		Services: vukalaravel.ServicesOf[*Services](),
		Map: func(u *User) vukalaravel.Identity {
			return vukalaravel.Identity{ID: strconv.Itoa(u.ID), Name: u.Name, Perms: []string{"orders.*"}}
		},
	})

	laravel.Run(laravel.Options{
		Users: []laravel.UserProvider{laravel.Users[User](users)},
		Services: laravel.BuildServices(func(env *config.Env, app *laravel.App) Services {
			return Services{Store: &OrderStore{orders: map[int]string{1: "a desk lamp", 2: "a standing desk", 7: "a mechanical keyboard"}}}
		}),
		Packages: []laravel.Package{vuka},
		Routes: laravel.Routes{Web: func(route *routing.Router, cfg *config.Config) {
			// live pages on the app's own router
			route.Handle("GET /", vuka.Page(&Counter{}, embed.Route("/")))
			route.Handle("GET /orders/{id}", vuka.Page(&Orders{}, embed.Route("/orders/{id}")))
			// an ordinary handler rendering a page with pre-set props
			route.Get("/featured", web.WrapHandler(featured(vuka)))
			// the app's own auth; the pages consume it as ctx.user
			route.Get("/signin", func(r *web.Request) *web.Response {
				u, _ := users.Find(r.Context(), "7")
				if err := auth.Login(r, u, false); err != nil {
					return web.Fail(err)
				}
				return web.Redirect("/")
			})
		}},
	})
}

package vukatest_test

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"

	"github.com/vuka-lang/vuka/embed/laravel/v2"
	"github.com/vuka-lang/vuka/embed/laravel/v2/vukatest"
	"github.com/vuka-lang/vuka/embed/v2"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
)

// Tally is a live component: Name and Start are props, Total its own state.
type Tally struct {
	vuka.Component
	Name    string
	Start   int
	Step    int
	Total   vuka.State[int]
	Updates vuka.State[int]
	Heard   vuka.State[string]
}

func (c *Tally) Mount(ctx context.Context) error {
	c.Total.Set(c.Start)
	c.Subscribe("room-" + c.Name)
	return nil
}

func (c *Tally) Update(ctx context.Context) error {
	c.Updates.Set(c.Updates.Get() + 1)
	return nil
}

func (c *Tally) Inc(ctx context.Context) error {
	c.Total.Set(c.Total.Get() + 1)
	return nil
}

func (c *Tally) Info(ctx context.Context, m vuka.Message) error {
	var s string
	m.Decode(&s)
	c.Heard.Set(s)
	return nil
}

// Shout is computed from the props and the state.
func (c *Tally) Shout() string { return c.Name + "=" + strconv.Itoa(c.Total.Get()) }

type Board struct {
	vuka.Component
	Title string
	Step  int
	Show  bool
}

func (b *Board) Retitle(ctx context.Context) error { b.Title += "!"; return nil }
func (b *Board) Faster(ctx context.Context) error  { b.Step++; return nil }
func (b *Board) Toggle(ctx context.Context) error  { b.Show = !b.Show; return nil }

var tallyFS = fstest.MapFS{
	"locked-board.vuka.html": {Data: []byte(`<main><components.Tally key="a" name="a"/></main>`)},
	"roster.vuka.html": {Data: []byte(`<ul>
  <li><button onClick={Reverse()}>reverse</button><button onClick={Drop()}>drop</button></li>
  for _, r := range Rows {
    <li><components.Tally key={r.id} name={r.name}/></li>
  }
</ul>`)},
	"board.vuka.html": {Data: []byte(`<main>
  <h1>{Title}</h1>
  <button onClick={Retitle()}>retitle</button>
  <button onClick={Faster()}>faster</button>
  <button onClick={Toggle()}>toggle</button>
  <components.Tally key="a" name="a" step={Step}/>
  <components.Tally key="b" name="b" start={10} step={Step}/>
  if Show {
    <components.Tally key="c" name="c" start={100}/>
  }
</main>`)},
	"components/tally.vuka.html": {Data: []byte(`<section class="tally">
  <p class="t">{Name}:{Total}</p>
  <p class="s">{Shout}</p>
  <p class="u">updates {Updates} step {Step}</p>
  <p class="h">heard {Heard}</p>
  <button onClick={Inc()}>inc {Name}</button>
</section>`)},
}

type LockedBoard struct{ vuka.Component }

type Row struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type Roster struct {
	vuka.Component
	Rows []Row
}

func (r *Roster) Reverse(ctx context.Context) error {
	slices.Reverse(r.Rows)
	return nil
}

func (r *Roster) Drop(ctx context.Context) error {
	r.Rows = r.Rows[1:]
	return nil
}

func newTallyApp(t *testing.T) (*laraveltest.Client, *vukalaravel.Package[User], *atomic.Int32) {
	t.Helper()
	pkg := vukalaravel.New[User](vukalaravel.Config[User]{
		Pages:      tallyFS,
		Components: []any{&Tally{}},
		Map:        func(u *User) vukalaravel.Identity { return vukalaravel.Identity{ID: strconv.Itoa(u.ID), Name: u.Name} },
	})
	t.Cleanup(func() { pkg.Close(context.Background()) })
	var hits atomic.Int32
	app := laraveltest.New(t, laravel.Options{
		Users:    []laravel.UserProvider{laravel.Users[User](users{byID: map[string]*User{"7": {ID: 7, Name: "ada"}}})},
		Packages: []laravel.Package{pkg},
		Routes: laravel.Routes{Web: func(route *routing.Router, cfg *config.Config) {
			route.Middleware(lock{}).Handle("/lockedboard", pkg.Page(&LockedBoard{}, vuka.Route("/lockedboard")))
			route.Handle("/roster", pkg.Page(&Roster{Rows: []Row{{1, "x"}, {2, "y"}, {3, "z"}}}, vuka.Route("/roster")))
			route.Middleware(count{&hits}).Handle("/board", pkg.Page(&Board{Title: "board"}, vuka.Route("/board")))
		}},
	}, laraveltest.Env(map[string]string{
		"APP_ENV": "testing", "APP_DEBUG": "false", "SESSION_DRIVER": "memory", "CACHE_STORE": "memory",
		"QUEUE_CONNECTION": "sync", "BROADCAST_CONNECTION": "discard", "BCRYPT_ROUNDS": "4", "OTEL_SDK_DISABLED": "true",
	}))
	app.Command("vuka:check").AssertSuccessful()
	return app, pkg, &hits
}

// Each placement is an instance, told apart by its key: its events change
// it alone, and they are requests through the page's route and middleware.
func TestLiveComponentInstancesKeepTheirOwnState(t *testing.T) {
	app, _, hits := newTallyApp(t)
	p := vukatest.Visit(t, app, "/board", vukatest.As(&User{ID: 7, Name: "ada"}))
	p.AssertSee("a:0").AssertSee("b:10").AssertSee("b=10").AssertDontSee("c:100")
	before := hits.Load()
	p.Click("inc a").Click("inc a")
	p.AssertSee("a:2").AssertSee("a=2").AssertSee("b:10")
	p.Click("inc b")
	p.AssertSee("a:2").AssertSee("b:11")
	if got := hits.Load() - before; got != 3 {
		t.Fatalf("the route's middleware saw %d of the 3 component events", got)
	}
}

// The parent rendering again, with the same props, leaves an instance's
// state; a changed prop runs Update; a placement that appears is mounted.
func TestLiveComponentSurvivesItsParentsRender(t *testing.T) {
	app, _, _ := newTallyApp(t)
	p := vukatest.Visit(t, app, "/board", vukatest.As(&User{ID: 7, Name: "ada"}))
	p.Click("inc a").Click("inc a")
	p.Click("retitle")
	p.AssertSee("board!").AssertSee("a:2").AssertSee("updates 0 step 0")
	p.Click("faster")
	p.AssertSee("updates 1 step 1").AssertSee("a:2")
	p.Click("faster")
	p.AssertSee("updates 2 step 2")
	p.Click("toggle")
	p.AssertSee("c:100").AssertSee("a:2")
	p.Click("inc c")
	p.AssertSee("c:101")
	p.Click("toggle")
	p.AssertDontSee("c:101")
	p.Click("toggle")
	p.AssertSee("c:100")
}

// A component subscribes to a topic as a page does, and a broadcast reaches
// its Info alone.
func TestLiveComponentHearsBroadcasts(t *testing.T) {
	app, pkg, _ := newTallyApp(t)
	p := vukatest.Visit(t, app, "/board", vukatest.As(&User{ID: 7, Name: "ada"}))
	if err := pkg.App().Publish(context.Background(), "room-b", "hello"); err != nil {
		t.Fatal(err)
	}
	p.AssertSee("heard hello")
	if n := strings.Count(p.Text(), "heard hello"); n != 1 {
		t.Fatalf("the broadcast reached %d instances, want the one subscribed:\n%s", n, p.Text())
	}
}

// In a loop an instance follows its key: reordering the rows carries their
// state, and a dropped row's instance goes.
func TestLiveComponentsInALoopFollowTheirKeys(t *testing.T) {
	app, _, _ := newTallyApp(t)
	p := vukatest.Visit(t, app, "/roster", vukatest.As(&User{ID: 7, Name: "ada"}))
	p.Click("inc y").Click("inc y").Click("inc z")
	p.AssertSee("y:2").AssertSee("z:1").AssertSee("x:0")
	p.Click("reverse")
	p.AssertSee("y:2").AssertSee("z:1").AssertSee("x:0")
	p.Click("drop")
	p.AssertDontSee("z:1").AssertSee("y:2").AssertSee("x:0")
}

// A component's events are the page route's requests, so its middleware
// refuses them as it refuses the page's own.
func TestLiveComponentEventsMeetTheRoutesMiddleware(t *testing.T) {
	app, _, _ := newTallyApp(t)
	p := vukatest.Visit(t, app, "/lockedboard", vukatest.As(&User{ID: 7, Name: "ada"}))
	p.AssertSee("a:0")
	p.Click("inc a").AssertStatus(403).AssertDontSee("a:1")
	if p.Failure() == "" {
		t.Fatal("a refused component event reports no failure")
	}
}

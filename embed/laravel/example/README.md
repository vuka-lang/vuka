# Live pages as a framework package

A Laravel-style Go app with two `.vuka.html` live pages installed as a
package of the framework: the app's router owns every route, the app's
session auth is the pages' `ctx.user`, and a page's injected fields
(`Store *OrderStore`) come from the app's own services, per call — there
is **no `embed.Provide` anywhere** in this program, and the framework's
ctx-based calls (`laravel.ServicesOf`, `auth.User`) work inside live
events exactly as in an ordinary handler.

```sh
cp .env.example .env    # set APP_KEY (see the file)
go run .                # http://localhost:8000
```

Under an air-style watcher, only Go edits rebuild the binary: with
APP_DEBUG the pages' markup reloads in process, so keep `resources/pages`
out of the watcher's include list.

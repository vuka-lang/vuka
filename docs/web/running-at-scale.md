# Running at Scale

[[toc]]

## Introduction

One process holds a few thousand open live pages with the defaults. This page is
for running tens of thousands: what a page costs, the options that lower it, and
the settings of the machine and the Go runtime around the app. The numbers come
from the load test in `examples/loadtest` of the web repository (see
[Measuring](#measuring)); the design is the
[30,000 connections RFC](https://github.com/vuka-lang/vuka/blob/main/docs/rfc/live-scale.md).

## What a Page Costs {#cost}

An open live page holds, in the app's process:

| | |
|---|---|
| its session | the page's component instances, their state, handlers and the render trees the browser holds. The trees are stored once for every page that shows the same markup |
| two goroutines | one runs the page's loop, one reads its socket. Their stacks are about 9 KB together (they were 13 KB) |
| its socket | the WebSocket's two 1 KB buffers (they were 4 KB each), its connection and the kernel's buffers (see [Kernel Buffers](#kernel-buffers)), which are not in the process's memory |

| Scenario (10,000 pages, KB a page: heap and stacks) | Before | Awake | Asleep, `LiveHibernateAfter(5s)` | Session asleep |
|---|---:|---:|---:|---:|
| `mem` | 83.8 | 68.7 (-18%) | 31.9 (-62%) | 593 bytes |
| `admin-popular` | 93.6 | 74.4 (-20%) | 33.2 (-65%) | 742 bytes |
| `admin-unique` | 62.0 | 48.8 (-21%) | 35.1 (-43%) | 502 bytes |

(Before and awake are the same app, before this work and as of 2.29.0, measured by the slope of memory against pages as the ramp joins them, the server's heap and stacks. A page of the admin mix, 20 to 25 component instances, holds about 75 KB awake; the cost grows with a page's instance count and the size of its state. "Asleep" is the same pages after `LiveHibernateAfter(5s)`: the ones that send events wake and sleep again.)


## Putting Idle Pages to Sleep {#hibernation}

`web.LiveHibernateAfter(d)` puts a joined page that sends and receives nothing
for `d` to sleep. Its session is written down as a few bytes and let go: its
components' state, and the ids of the markup the browser holds, in about two
bytes for each component, where the session held tens of kilobytes. The
page keeps its socket, its subscriptions and the trees its browser shows (which
the table of stored trees holds once for all pages). The next event, broadcast
or navigation makes the session again before it is handled, so a broadcast to a
page that sleeps reaches its components' `Update` methods and is rendered as it
is for a page that never slept.

<!-- go:fragment -->
```go
app := web.New(
	web.LiveHibernateAfter(30*time.Second),
	web.LiveIdleTimeout(30*time.Minute), // ends a page asleep as one awake
)
```

It is off by default. A page sleeps when everything its components hold can be
read back as it was:

- A component of plain data sleeps: numbers, strings, slices, maps, structs and
  times, in its unexported fields (and a routed page's exported ones; a parent
  sets the exported fields of the components it renders again as it renders).
- A host component (the [embedded](/guide/embedding) engine's, Python's) sleeps
  when its state is JSON the engine holds none of: no stream rows, presence, upload files
  or form fields. The host is not called when the page falls asleep or wakes;
  if the page ends asleep it is told the instance is gone, as when a page
  closes. `vuka-engine` takes `--hibernate-after`, and the embedded engine's
  `engine.Config` a `HibernateAfter`.
- A page with services sleeps: a pointer or interface field that holds what the
  app's injector gives for its type (a store, a client, the user) is not
  written; the injector fills it again when the page wakes. A `ui.State` field,
  a form with no record behind it and no submit under way (its values, baseline
  and errors are written), and an `Unmount` hook (it runs if the page ends
  asleep) sleep too. A page stays awake when a component holds a pointer,
  interface, func or channel that is set and isn't one the injector gives, or
  memory two of its fields share, or has a deferred group, a pinned form error,
  a stream, an open `Call`, a field kept in the address, a `Temporary` region, a
  shared or kept state. It is tried again after its next activity. `App.LiveSleepStats` counts the pages
  that stayed awake.

A render must be a function of the component's state and props, as it must be for
a skipped render or a `ui.Guard`. A page that renders another markup after it
wakes than the browser shows is sent the difference with its next reply, and
`VUKA_LIVE_VERIFY=1` fails the wake.

A woken page costs its first message a render of the whole page (about the
cost of a join, without the HTTP request), and a broadcast to many sleeping
pages wakes them under the same permits as the renders of a broadcast, a few
at a time.

What a page asleep still holds is its socket, its two goroutines (8 KB of
stacks), its connection's state, the request it joined with and the hub's
entries for it: about 32 to 35 KB of the process's memory, against 49 to 75 KB awake and
tens of kilobytes more when its session holds more. The session itself is 500
to 750 bytes. The first message after a sleep adds a render of the whole page
to its reply: for ui's demo page, a board of keyed counters, about 0.3 ms next
to the event's own 0.3 ms (`BenchmarkHibernateWake` and `BenchmarkEventAwake`).

## Buffers and Compression {#buffers}

- **WebSocket buffers.** A live socket holds a 1 KB read buffer and a 1 KB write
  buffer for as long as it is open (the library's default is 4 KB each). Frames
  are encoded in buffers from a pool, so an idle page holds none.
- **Compression.** The default, `web.NoContextTakeover`, holds no compressor for
  an open socket. `web.ContextTakeover` holds about 800 KB for each (8 GB at 10,000
  sockets) and is not an option at this scale. `web.LiveCompression(web.Off)`
  is right for pages whose frames are small (messages under 256 bytes are never
  compressed), or behind a proxy that compresses WebSocket traffic itself.

### Kernel Buffers {#kernel-buffers}

`web.LiveSocketBuffers(n)` sets the kernel's send and receive buffers
(`SO_SNDBUF`, `SO_RCVBUF`) of each live socket: 32 KB by default, 0 for the
system's. The system's grow with a socket's traffic, up to megabytes, and are
kernel memory the process's own never shows. Live frames are small, and a
page of hundreds of kilobytes still arrives, in more round trips; the first
transfer of a connection is paced by TCP's slow start anyway. Raise it for
pages whose first render is large and whose browsers are far away.

## The Machine {#machine}

- **Open files.** Each socket is a descriptor: `ulimit -n` (or the service's
  `LimitNOFILE`) above `web.LiveMaxConns` plus the app's own, for the
  process behind the proxy and for the proxy.
- **The listen backlog.** Go listens with `net.core.somaxconn` (Linux) as its
  backlog, 4096 on current kernels and 128 on older ones and on macOS
  (`kern.ipc.somaxconn`). Pages that reconnect together, after a deploy,
  need it above the arrival rate, with `net.ipv4.tcp_max_syn_backlog`.
- **Ports.** A proxy or a load generator dialling one address runs out of
  ephemeral ports at about 28,000 connections to it on Linux
  (`net.ipv4.ip_local_port_range`) and 16,000 on macOS.
- **Conntrack.** A firewall that tracks connections needs a table larger than
  the sockets (`net.netfilter.nf_conntrack_max`).

## The Go Runtime {#runtime}

- **`GOMEMLIMIT`.** Set it below the container's memory limit, at about 90% of
  it, so that the collector works harder before the kernel kills the process.
  The limit counts everything the runtime holds, goroutine stacks included
  and kernel socket buffers excluded, so leave room for those and for the
  process's other memory: a limit set too close makes the collector run
  continuously as the heap nears it, which costs more than the memory it saves.
  `GOGC` can stay at its default; `GOMEMLIMIT` takes over when the heap nears it.

```sh
# a container limited to 4 GiB
GOMEMLIMIT=3600MiB ./app
```

- **`GOMAXPROCS`.** Match it to the container's CPU quota, not the machine's
  cores. Go 1.25 and later follow the cgroup's limit by themselves; an
  older toolchain, or a fractional quota, needs it set (`GOMAXPROCS=4`, or
  `go.uber.org/automaxprocs`). More threads than the quota allows only make
  the container wait on its throttling.
- **GC pauses** don't grow with the number of pages: the load test's longest
  were about a millisecond at 10,000.

## Limits {#limits}

`web.LiveMaxConns` is 10,000 by default and a socket beyond it is refused with
503; raise it to the number the machine can hold, with the
[limits](/web/live#limits-on-connections) of the other options. Beyond one
process, several replicas share `web.LiveKey` and `web.WithRelay`
([Running Several Replicas](/web/deployment#running-several-replicas)).

## Measuring {#measuring}

`examples/loadtest` in the web repository is the harness: a protocol-speaking
client that ramps pages to the count asked for, sends events, broadcasts and a
storm, and records the server's memory per page (the slope of the ramp),
event round trips and broadcast latency to the last subscriber. Its
`admin-popular` and `admin-unique` scenarios are an admin app's pages (a layout
with a per-user header, list, detail and form pages), most users on the list's
default view or most on a record's own page. Its README says how to run it.

RSS by the same slope, which also counts memory the runtime holds but doesn't
use:

| Scenario | RSS a page before | RSS awake | RSS asleep |
|---|---:|---:|---:|
| `admin-popular` | 113.2 KB | 97.0 KB (-14%) | 44.3 KB (-61%) |
| `admin-unique` | 72.7 KB | 61.6 KB (-15%) | 47.5 KB (-35%) |

Numbers vary from run to run by a kilobyte or two a page on a machine doing other
work; the tables above are single runs, before and after back to back.

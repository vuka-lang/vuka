// vuka-islands: a Vite plugin that builds a host app's own components —
// the Vue or React components it already uses — into the islands layout
// vuka's engine serves (manifest.json + hashed chunks under i/), so
// .vuka.html pages can place them with <island:Name …/>.
//
// One island per file under dir, named by it: .vue (Vue), .tsx/.jsx
// (React) and .ts/.js (exporting mount(el, props, ctx) →
// { update, destroy } itself).
//
// In the app's own vite.config — one config, one build:
//
//	import vukaIslands from './vite/vuka-islands.mjs' // vuka:install writes it
//	export default defineConfig({ plugins: [vue(), vukaIslands()] })
//
//   - `vite dev` serves the islands with hot reload and writes their manifest
//     (dev server URLs) to hot/manifest.json, which the app follows in
//     debug (embed/laravel Config.IslandsHot); the file is removed when the
//     dev server stops.
//   - `vite build` then builds the islands too, into <outDir>/vuka (the
//     layout Config.IslandsFS embeds): its own small build for the
//     chunks, so what the engine serves at /_vuka/i/ needs nothing from
//     the app's bundle. Its extra plugins (Tailwind, say) go in
//     `plugins`.
//
// Or from a second, tiny config beside the app's own
// (vite.islands.config.mjs), with `out` naming the directory built:
//
//	export default defineConfig({ plugins: [vue(), vukaIslands({
//	  dir: 'resources/js/islands',
//	  out: 'storage/vuka-islands',     // what embed.Islands / Config.Islands names
//	})] })
//
// Build: `vite build -c vite.islands.config.mjs`; development:
// `vite build -c vite.islands.config.mjs --watch` beside the app — the
// engine follows the directory, and a rebuilt island remounts on open
// pages without a reload.

import { existsSync, mkdirSync, readdirSync, rmSync, writeFileSync } from 'node:fs'
import { resolve, dirname, extname, basename } from 'node:path'

const prefix = '\0vuka-island:'
// The build's one fixed input: Rollup and Rolldown refuse a build with no
// input, and the islands are emitted as chunks of their own at the start
// of every build, so a watch picks up an island added or removed since.
// It is empty and never written out.
const placeholder = '\0vuka-islands:entry'

const frameworks = { '.vue': 'vue', '.tsx': 'react', '.jsx': 'react' }

// scan lists the islands in root: one per file, named by it.
function scan(root) {
  let files = []
  try { files = readdirSync(root) } catch { files = [] }
  const islands = {}
  for (const f of files.sort()) {
    const ext = extname(f).toLowerCase()
    if (!['.vue', '.tsx', '.jsx', '.ts', '.js'].includes(ext)) continue
    if (f.endsWith('.d.ts') || f.includes('.test.') || f.includes('.spec.') || f.startsWith('_')) continue
    const name = basename(f, ext)
    islands[name] = { file: resolve(root, f), framework: frameworks[ext] || '' }
  }
  return islands
}

// wrapper is the module an island is built from: the vanilla mount
// contract over the island's component. dev adds the dev server's client,
// which hot-updates the component in place.
function wrapper(is, dev) {
  const file = JSON.stringify(is.file)
  const client = dev ? "import '/@vite/client'\n" : ''
  switch (is.framework) {
    case 'vue':
      return `${client}import { createApp, h, reactive } from 'vue'
import Component from ${file}

export function mount(el, props) {
  const state = reactive({ ...props })
  const app = createApp({ render: () => h(Component, state) })
  app.mount(el)
  return {
    update(next) {
      for (const k of Object.keys(state)) if (!(k in next)) delete state[k]
      Object.assign(state, next)
    },
    destroy() { app.unmount() },
  }
}
`
    case 'react':
      return `${client}import React from 'react'
import { createRoot } from 'react-dom/client'
import Component from ${file}

export function mount(el, props, ctx) {
  const root = createRoot(el)
  root.render(React.createElement(Component, props))
  return {
    update(next) { root.render(React.createElement(Component, next)) },
    destroy() { root.unmount() },
  }
}
`
    default:
      // vanilla contract: the file exports mount(el, props, ctx) itself
      return `${client}export { mount } from ${file}\n`
  }
}

// chunkPath is a built file's path relative to the directory the engine
// serves chunks from (/_vuka/i/): the manifest names files, not paths.
const chunkPath = (fileName) => fileName.replace(/^i\//, '')

function islandsBuild({ dir, out }) {
  let root = ''
  let islands = {}
  let logger = console
  // kept for the whole watch: a path dropped from the watch set between
  // rebuilds can take the watch on dir with it
  const watched = new Set()
  return {
    name: 'vuka-islands',
    config(cfg) {
      root = resolve(cfg.root || '.', dir)
      return {
        // only manifest.json + i/ belong in out: never the app's public/
        publicDir: false,
        build: {
          outDir: out,
          emptyOutDir: true, // a rebuild leaves no stale chunks
          copyPublicDir: false,
          manifest: false,
          rollupOptions: {
            input: { 'vuka-islands': placeholder },
            output: {
              entryFileNames: 'i/[name]-[hash].js',
              chunkFileNames: 'i/[name]-[hash].js',
              assetFileNames: 'i/[name]-[hash][extname]',
              format: 'es',
            },
          },
        },
      }
    },
    configResolved(cfg) {
      if (cfg.logger) logger = cfg.logger
    },
    buildStart() {
      islands = scan(root)
      if (!Object.keys(islands).length) {
        logger.info(`vuka-islands: no islands under ${dir} yet, so the manifest is empty`)
      }
      // a watch rebuilds when an island is added to or removed from dir,
      // or, while dir doesn't exist yet, when it is created
      let watch = root
      while (!existsSync(watch) && dirname(watch) !== watch) watch = dirname(watch)
      watched.add(watch)
      for (const w of watched) this.addWatchFile(w)
      for (const name of Object.keys(islands)) {
        this.emitFile({ type: 'chunk', id: prefix + name, name, preserveSignature: 'strict' })
      }
    },
    resolveId(id) {
      if (id === placeholder || id.startsWith(prefix)) return id
      return null
    },
    load(id) {
      if (id === placeholder) return 'export {}\n'
      if (!id.startsWith(prefix)) return null
      const is = islands[id.slice(prefix.length)]
      return is ? wrapper(is, false) : null
    },
    generateBundle(_, bundle) {
      const manifest = { islands: {} }
      const css = []
      for (const [fileName, chunk] of Object.entries(bundle)) {
        if (chunk.type === 'chunk' && chunk.facadeModuleId === placeholder) {
          delete bundle[fileName]
          continue
        }
        if (chunk.type === 'chunk' && chunk.isEntry && islands[chunk.name]) {
          // every entry speaks the vanilla contract (the frameworks are
          // wrapped above), so no adapter chunk and no framework field
          manifest.islands[chunk.name] = { name: chunk.name, module: chunkPath(fileName) }
        }
        if (chunk.type === 'asset' && fileName.endsWith('.css')) css.push(chunkPath(fileName))
      }
      if (css.length) manifest.islandCSS = css
      this.emitFile({ type: 'asset', fileName: 'manifest.json', source: JSON.stringify(manifest, null, 2) + '\n' })
    },
  }
}

async function frameworkPlugins(islands) {
  const need = new Set(Object.values(islands).map((i) => i.framework).filter(Boolean))
  const load = {
    vue: ['@vitejs/plugin-vue', 'Vue islands'],
    react: ['@vitejs/plugin-react', 'React islands'],
  }
  const out = []
  for (const fw of need) {
    const [pkg, what] = load[fw]
    try {
      out.push((await import(pkg)).default())
    } catch {
      throw new Error(`vuka-islands: ${what} need ${pkg}: npm install -D ${pkg}`)
    }
  }
  return out
}

// islandsInApp is the plugin inside the app's own config: the dev server
// serves the islands, the app's build builds them.
function islandsInApp({ dir, dist, hot, plugins }) {
  let cfg
  let root = ''
  const manifest = () => resolve(cfg.root, hot, 'manifest.json')
  const clean = () => rmSync(manifest(), { force: true })
  return {
    name: 'vuka-islands:app',
    configResolved(c) {
      cfg = c
      root = resolve(c.root, dir)
    },
    resolveId(id) {
      return id.startsWith(prefix) ? id : null
    },
    load(id) {
      if (!id.startsWith(prefix) || cfg.command !== 'serve') return null
      const is = scan(root)[id.slice(prefix.length)]
      return is ? wrapper(is, true) : null
    },
    configureServer(server) {
      const write = () => {
        const addr = server.httpServer?.address()
        if (!addr || typeof addr === 'string') return
        const host = typeof cfg.server.host === 'string' && !['0.0.0.0', '::'].includes(cfg.server.host) ? cfg.server.host : 'localhost'
        const origin = `${cfg.server.https ? 'https' : 'http'}://${host}:${addr.port}${cfg.base === './' ? '/' : cfg.base}`
        const islands = {}
        for (const name of Object.keys(scan(root))) {
          islands[name] = { name, module: `${origin}@id/__x00__vuka-island:${name}` }
        }
        mkdirSync(dirname(manifest()), { recursive: true })
        writeFileSync(manifest(), JSON.stringify({ dev: { pid: process.pid, origin }, islands }, null, 2) + '\n')
      }
      server.httpServer?.once('listening', write)
      // an island added or removed while serving: the manifest follows
      server.watcher.on('add', (f) => f.startsWith(root) && write())
      server.watcher.on('unlink', (f) => f.startsWith(root) && write())
      server.httpServer?.once('close', clean)
      process.once('exit', clean)
    },
    async closeBundle() {
      if (cfg.command !== 'build' || cfg.build.ssr) return
      const islands = scan(root)
      const { build } = await import('vite')
      await build({
        root: cfg.root,
        configFile: false,
        logLevel: cfg.logLevel === 'info' ? 'warn' : cfg.logLevel,
        resolve: { alias: cfg.resolve.alias },
        plugins: [...(await frameworkPlugins(islands)), ...plugins, islandsBuild({ dir, out: resolve(cfg.root, cfg.build.outDir, dist) })],
      })
    },
  }
}

export default function vukaIslands({
  dir = 'resources/js/islands',
  out,
  dist = 'vuka',
  hot = 'storage/vuka-islands',
  plugins = [],
} = {}) {
  return out ? islandsBuild({ dir, out }) : islandsInApp({ dir, dist, hot, plugins })
}

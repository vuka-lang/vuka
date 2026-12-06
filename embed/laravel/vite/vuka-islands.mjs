// vuka-islands: a Vite plugin that builds a host app's own components —
// the React/vanilla components it already uses — into the islands layout
// vuka's engine serves (manifest.json + hashed chunks under i/), so
// .vuka.html pages can place them with <island:Name …/>.
//
// Use it from a second, tiny Vite config beside the app's own
// (vite.islands.config.mjs):
//
//	import { defineConfig } from 'vite'
//	import react from '@vitejs/plugin-react'
//	import vukaIslands from 'github.com/vuka-lang/vuka/embed/laravel/vite/vuka-islands.mjs' // vendor or copy it
//	export default defineConfig({ plugins: [react(), vukaIslands({
//	  dir: 'resources/js/islands',      // one island per file, named by it
//	  out: 'storage/vuka-islands',      // what embed.Islands / Config.Islands names
//	})] })
//
// Build: `vite build -c vite.islands.config.mjs`; development:
// `vite build -c vite.islands.config.mjs --watch` beside the app — the
// engine follows the directory, and a rebuilt island remounts on open
// pages without a reload.
//
// A .tsx/.jsx island is wrapped in the vanilla mount contract with
// react-dom (mount(el, props) → { update, destroy }); a .ts/.js island
// exports mount itself and passes through.

import { existsSync, readdirSync } from 'node:fs'
import { resolve, dirname, extname, basename } from 'node:path'

const prefix = '\0vuka-island:'
// The build's one fixed input: Rollup and Rolldown refuse a build with no
// input, and the islands are emitted as chunks of their own at the start
// of every build, so a watch picks up an island added or removed since.
// It is empty and never written out.
const placeholder = '\0vuka-islands:entry'

// scan lists the islands in root: one per file, named by it.
function scan(root) {
  let files = []
  try { files = readdirSync(root) } catch { files = [] }
  const islands = {}
  for (const f of files.sort()) {
    const ext = extname(f).toLowerCase()
    if (!['.tsx', '.jsx', '.ts', '.js'].includes(ext)) continue
    if (f.endsWith('.d.ts') || f.includes('.test.') || f.includes('.spec.') || f.startsWith('_')) continue
    const name = basename(f, ext)
    islands[name] = { file: resolve(root, f), react: ext === '.tsx' || ext === '.jsx' }
  }
  return islands
}

export default function vukaIslands({ dir = 'resources/js/islands', out = 'storage/vuka-islands' } = {}) {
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
        this.emitFile({ type: 'chunk', id: prefix + name, name })
      }
    },
    resolveId(id) {
      if (id === placeholder || id.startsWith(prefix)) return id
      return null
    },
    load(id) {
      if (id === placeholder) return 'export {}\n'
      if (!id.startsWith(prefix)) return null
      const name = id.slice(prefix.length)
      const is = islands[name]
      if (!is) return null
      if (!is.react) {
        // vanilla contract: the file exports mount(el, props, ctx) itself
        return `export { mount } from ${JSON.stringify(is.file)}\n`
      }
      return `
import React from 'react'
import { createRoot } from 'react-dom/client'
import Component from ${JSON.stringify(is.file)}

export function mount(el, props, ctx) {
  const root = createRoot(el)
  root.render(React.createElement(Component, props))
  return {
    update(next) { root.render(React.createElement(Component, next)) },
    destroy() { root.unmount() },
  }
}
`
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
          // every entry speaks the vanilla contract (React is wrapped
          // above), so no adapter chunk and no framework field
          manifest.islands[chunk.name] = { name: chunk.name, module: fileName }
        }
        if (chunk.type === 'asset' && fileName.endsWith('.css')) css.push(fileName)
      }
      if (css.length) manifest.islandCSS = css
      this.emitFile({ type: 'asset', fileName: 'manifest.json', source: JSON.stringify(manifest, null, 2) + '\n' })
    },
  }
}

import type { Plugin, PluginOption } from 'vite'

export interface VukaIslandsOptions {
  /** The islands' directory, one component per file. */
  dir?: string
  /** A separate build's output directory; set, the plugin only builds the islands there. */
  out?: string
  /** The islands' directory inside the app's build output. */
  dist?: string
  /** Where a running dev server writes the islands' manifest. */
  hot?: string
  /** Extra plugins for the islands' own build. */
  plugins?: PluginOption[]
}

export default function vukaIslands(options?: VukaIslandsOptions): Plugin

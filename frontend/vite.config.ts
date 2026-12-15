/// <reference types="vitest/config" />
import { defineConfig, type Plugin } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import { readdirSync, readFileSync } from "node:fs";
import { createRequire } from "node:module";
import { dirname, join } from "node:path";

/**
 * The Content Security Policy, carried over from the Electron shell's `app://` protocol handler
 * with one required change: `connect-src` is `'self'` rather than `'none'`.
 *
 * The Wails runtime reaches Go through requests to the page's own origin — `wails://localhost` on
 * macOS, `http://wails.localhost` on Windows — so `'none'` would block every command the app makes.
 * `'self'` is still a closed door to the network: nothing may contact a remote host from the
 * renderer, which is the property the original policy was protecting.
 *
 * `'unsafe-eval'` stays for the API client's Postman-style scripts (`lib/api/sandbox.ts` builds a
 * `new Function`).
 *
 * `frame-src` names one path and nothing else: the Archify pages the asset server serves for the
 * in-app viewer (ARCHIFY-004, SEC rule in 10-security.md). By path rather than `'self'`, because a
 * frame allowed the whole origin could be navigated to the runtime endpoint `/wails/runtime`, which
 * takes a call in its query string. Everything else is unchanged from 2.x.
 */
const ARCHIFY_VIEW = "/archify-view/";

const CSP = [
  "default-src 'self'",
  "script-src 'self' 'unsafe-eval'",
  "style-src 'self' 'unsafe-inline'",
  "img-src 'self' data:",
  "font-src 'self'",
  "worker-src 'self'",
  "connect-src 'self'",
  "object-src 'none'",
  "base-uri 'none'",
  "form-action 'none'",
  `frame-src wails://localhost${ARCHIFY_VIEW} http://wails.localhost${ARCHIFY_VIEW}`,
].join("; ");

/**
 * Injects the policy into production builds only.
 *
 * Not in dev: Vite's dev server needs a websocket to localhost for HMR, which `connect-src 'self'`
 * would refuse, and a policy that only exists in the build nobody runs locally is a policy that
 * gets discovered in a release.
 */
function contentSecurityPolicy(): Plugin {
  return {
    name: "coraflow-csp",
    apply: "build",
    transformIndexHtml(html) {
      return {
        html,
        tags: [
          {
            tag: "meta",
            attrs: { "http-equiv": "Content-Security-Policy", content: CSP },
            injectTo: "head-prepend",
          },
        ],
      };
    },
  };
}

/** The directory the Material Icon Theme's SVGs are served from. `MATERIAL_ICONS_BASE` in
 * `src/lib/materialIcons.ts` points at it. */
const MATERIAL_ICONS_DIR = "material-icons";

/** Where the installed `material-icon-theme` keeps its SVGs, found through Node's resolver so a
 * change in how pnpm lays out `node_modules` does not move it. */
function materialIconsSource(): string {
  const require = createRequire(import.meta.url);
  return join(dirname(require.resolve("material-icon-theme/package.json")), "icons");
}

/** A name the icons directory may hold: no separator, no `..`, so a request cannot leave it. */
export function isMaterialIconName(name: string): boolean {
  return /^[a-z0-9][a-z0-9_.-]*\.svg$/i.test(name) && !name.includes("..");
}

/**
 * Serves the file icons (`src/lib/materialIcons.ts`) as files beside the page.
 *
 * Not through the module graph: `import.meta.glob` would hand Vite all 1 261 SVGs, and the many
 * under its 4 KB inline limit would land in the JS as `data:` URLs — about 5 MB the app would parse
 * at start for the dozen icons a screen shows. As files, the WebView fetches each one the first
 * time it is drawn and caches it, and the CSP's `img-src 'self'` already allows them.
 */
function materialIcons(): Plugin {
  const source = materialIconsSource();
  return {
    name: "coraflow-material-icons",
    configureServer(server) {
      server.middlewares.use(`/${MATERIAL_ICONS_DIR}`, (req, res, next) => {
        // Not decoded: no icon's name has a character that needs escaping, so an escaped one is
        // not an icon.
        const name = (req.url ?? "").replace(/[?#].*$/, "").replace(/^\//, "");
        if (!isMaterialIconName(name)) return next();
        try {
          const svg = readFileSync(join(source, name));
          res.setHeader("Content-Type", "image/svg+xml");
          res.end(svg);
        } catch {
          // Not one of the theme's icons: let Vite answer it, with its own 404.
          next();
        }
      });
    },
    generateBundle() {
      for (const name of readdirSync(source)) {
        if (!isMaterialIconName(name)) continue;
        this.emitFile({
          type: "asset",
          fileName: `${MATERIAL_ICONS_DIR}/${name}`,
          source: readFileSync(join(source, name)),
        });
      }
    },
  };
}

/** Vite's per-asset inlining decision: never for a font file, the default for anything else. */
export function inlineAsset(filePath: string): boolean | undefined {
  return /\.(woff2?|ttf|otf|eot)$/i.test(filePath) ? false : undefined;
}

// https://vite.dev/config/
export default defineConfig({
  plugins: [react(), tailwindcss(), contentSecurityPolicy(), materialIcons()],

  // Assets are referenced relatively so the built renderer works under the shell's `app://`
  // protocol handler. Absolute `/assets/…` paths would resolve against the protocol root and 404
  // in a packaged build while working fine in dev — the worst kind of difference to debug.
  base: "./",

  server: {
    // The shell's dev mode points at this exact URL, so the port is fixed. Failing fast on a
    // collision beats the shell silently loading someone else's dev server.
    port: 1420,
    strictPort: true,
  },

  build: {
    // Monaco is its own chunk now, loaded when an editor is first opened, so this is back to being
    // a signal instead of an excuse. It was 4000 while everything shipped as one 21 MB bundle --
    // a threshold nothing could ever cross, which trains everyone to ignore it. 1000 is above the
    // app's own code and below anything that would be worth splitting again.
    //
    // No `manualChunks`: Rollup already hoists what several lazy entries share into one chunk, and
    // hand-written chunk boundaries would go stale the moment an import moves.
    chunkSizeWarningLimit: 1000,

    // Fonts always ship as files. Vite inlines any asset under 4 KB as a `data:` URL, and one of
    // JetBrains Mono's subsets (cyrillic-ext) is that small — but the CSP's `font-src 'self'`
    // refuses `data:`, so that subset was blocked in every build and its text fell back to
    // another font. Keeping fonts out of the inliner holds the policy tight instead of widening it.
    // `undefined` leaves every other asset to Vite's default.
    assetsInlineLimit: inlineAsset,
  },

  // Vitest reads this same config, so tests resolve modules exactly the way the app does. That is
  // the whole reason it is here rather than `node --test`: `renderer/src` is full of extensionless
  // relative imports, which Node's resolver rejects and Vite's accepts.
  test: {
    // The default, stated rather than implied: logic tests touch no DOM. A component test opts into
    // one with a `// @vitest-environment jsdom` first line, so the DOM is paid for only where a
    // component is rendered — and those are `.test.tsx`, which is how to tell them apart.
    environment: "node",

    // Tests live beside what they test. The i18n check is the exception: it reads
    // `translations.ts` as text rather than importing it, so it sits in `scripts/`.
    include: ["src/**/*.test.ts", "src/**/*.test.tsx", "scripts/**/*.test.mjs"],
  },
});

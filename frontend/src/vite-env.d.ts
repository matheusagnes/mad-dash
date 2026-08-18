/// <reference types="vite/client" />

interface ImportMetaEnv {
  readonly VITE_API_URL?: string;
  readonly VITE_EMBED_ALLOWED_ORIGINS?: string;
  /** Origin serving embed.html in the EmbedModal snippet (default: own origin). */
  readonly VITE_EMBED_ORIGIN?: string;
  readonly VITE_APP_NAME?: string;
  /**
   * Base URL where this install publishes the `docs/` folder (no trailing
   * slash). Unset = the help popovers show the doc file path instead of a
   * link, so a fork never ships a 404.
   */
  readonly VITE_DOCS_URL?: string;
}

interface ImportMeta {
  readonly env: ImportMetaEnv;
}

# Cafe Contigo frontend

The browser client is a Vite application using React and TypeScript. It will
eventually be built into static assets served by the Go application.

## UI foundation

The component layer uses HeroUI v3 with Tailwind CSS v4. HeroUI v3 is
CSS-first, so it does not require a React provider or a JavaScript theme
configuration.

- `src/index.css` imports Tailwind and HeroUI, then defines the warm/light Cafe
  Contigo theme tokens.
- `src/App.tsx` is a small component showcase for buttons, chips, and compound
  cards.
- `index.html` applies the `cafe-contigo` theme to the document root.

Keep application colors semantic (`--accent`, `--surface`, `--foreground`, and
related tokens) so HeroUI components and custom UI stay visually aligned.

## Run the UI

From the repository root:

```sh
cd frontend
npm install
npm run dev
```

Open http://localhost:5173 in a browser. Stop the development server with
`Ctrl+C`.

## Checks

```sh
npm run lint
npm run build
```

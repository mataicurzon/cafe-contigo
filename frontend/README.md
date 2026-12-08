# Cafe Contigo frontend

The browser client is a Vite application using React and TypeScript. The Go
application serves its production build from `frontend/dist`.

## UI foundation

The component layer uses HeroUI v3 with Tailwind CSS v4. HeroUI v3 is
CSS-first, so it does not require a React provider or a JavaScript theme
configuration.

- `src/index.css` imports Tailwind and HeroUI, then defines the warm/light Cafe
  Contigo theme tokens.
- `src/App.tsx` is the component showcase at `/`.
- `src/AdminPages.tsx` provides the host sign-in, session list and creation,
  session detail, and public link preview. TanStack Router handles these routes;
  TanStack Query handles API requests and cached session data.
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

Run the Go server on port 3000 with a migrated database and configured admin
tenant/passcode. Vite proxies `/api` to that server. Open
http://localhost:5173/admin/login, sign in with the configured cafe slug and
passcode, then create a draft session. Its detail page lets the host edit the
session, open or close it, and copy the `/s/{slug}` guest URL. The public URL
currently shows a session preview; guest sign-in belongs to a later ticket.

Stop the development server with `Ctrl+C`.

## Checks

From the repository root, run `npm --prefix frontend ci` to install dependencies
and `make test` to run all backend and frontend unit/component tests. Use
`make test-frontend` to run only the frontend suite.

For frontend checks from this directory:

```sh
npm run lint
npm run build
npm run test
```

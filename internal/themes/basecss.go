package themes

// BaseCSSPath is where the host serves the small stylesheet that gives the
// injected zones their default layout. Themes may override every rule; the sheet
// only prevents unstyled lists and broken images when a theme leaves a zone bare.
const BaseCSSPath = "/theme-runtime/base.css"

// BaseCSS is the host stylesheet for injected zones. Everything is namespaced
// with pp- so a theme can style or replace it without collisions.
const BaseCSS = `:root {
  --pp-primary: #1f6feb;
  --pp-ink: #16181d;
  --pp-muted: #5b6472;
  --pp-line: rgba(22, 24, 29, 0.12);
  --pp-surface: #ffffff;
}
.pp-nav ul {
  display: flex;
  flex-wrap: wrap;
  gap: 0.25rem 1.25rem;
  margin: 0;
  padding: 0;
  list-style: none;
}
.pp-nav ul ul {
  gap: 0.25rem 0.75rem;
  margin-top: 0.35rem;
  font-size: 0.92em;
}
.pp-nav a,
.pp-footer a {
  color: inherit;
  text-decoration: none;
}
.pp-nav a:hover,
.pp-footer a:hover {
  color: var(--pp-primary);
}
.pp-announce {
  border-bottom: 1px solid var(--pp-line);
  font-size: 0.92rem;
  padding: 0.55rem 0;
}
.pp-announce p {
  margin: 0;
}
.pp-footer {
  border-top: 1px solid var(--pp-line);
  display: grid;
  gap: 1.5rem;
  grid-template-columns: minmax(0, 1.4fr) minmax(0, 2fr);
  padding: 2rem 0;
}
.pp-footer-brand strong {
  display: block;
  font-size: 1.05rem;
}
.pp-footer-sub {
  color: var(--pp-muted);
  display: block;
  font-size: 0.85rem;
}
.pp-footer-brand p {
  color: var(--pp-muted);
  margin: 0.6rem 0 0;
}
.pp-footer-columns {
  display: grid;
  gap: 1rem;
  grid-template-columns: repeat(auto-fit, minmax(8rem, 1fr));
}
.pp-footer-column h4 {
  font-size: 0.78rem;
  letter-spacing: 0.08em;
  margin: 0 0 0.5rem;
  text-transform: uppercase;
}
.pp-footer-column ul,
.pp-footer-social {
  display: grid;
  gap: 0.35rem;
  list-style: none;
  margin: 0;
  padding: 0;
}
.pp-footer-social {
  display: flex;
  flex-wrap: wrap;
  gap: 0.9rem;
}
.pp-footer-bottom {
  border-top: 1px solid var(--pp-line);
  color: var(--pp-muted);
  display: flex;
  flex-wrap: wrap;
  font-size: 0.85rem;
  gap: 0.5rem 1.5rem;
  grid-column: 1 / -1;
  justify-content: space-between;
  padding-top: 1rem;
}
.pp-meta {
  color: var(--pp-muted);
  display: flex;
  flex-wrap: wrap;
  font-size: 0.88rem;
  gap: 0.5rem 1rem;
}
.pp-tag {
  border: 1px solid var(--pp-line);
  border-radius: 999px;
  padding: 0.05rem 0.55rem;
}
[data-pp-zone="content"] img,
[data-pp-zone="content"] video {
  height: auto;
  max-width: 100%;
}
.pp-editor-frame {
  border: 0;
  display: block;
  min-height: 100vh;
  width: 100%;
}
@media (max-width: 760px) {
  .pp-footer {
    grid-template-columns: minmax(0, 1fr);
  }
}
`

// Applies the remembered theme before the first paint (no dark flash).
// A file rather than an inline script, so the CSP needs no 'unsafe-inline'.
try {
  if (localStorage.getItem('atlas.theme') === 'clair') {
    document.documentElement.classList.replace('dark', 'light')
  }
} catch {
  // Storage blocked: dark theme.
}

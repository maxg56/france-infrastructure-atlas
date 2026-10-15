import { useCallback, useEffect, useState } from 'react'

export type Theme = 'sombre' | 'clair'

const KEY = 'atlas.theme'

/** The reader's theme, from local storage (dark by default). */
export function storedTheme(): Theme {
  try {
    return localStorage.getItem(KEY) === 'clair' ? 'clair' : 'sombre'
  } catch {
    return 'sombre'
  }
}

/** The UI theme, applied on <html> and remembered in local storage. */
export function useTheme(): [Theme, (t: Theme) => void] {
  const [theme, setTheme] = useState<Theme>(storedTheme)
  useEffect(() => {
    document.documentElement.classList.toggle('light', theme === 'clair')
    document.documentElement.classList.toggle('dark', theme === 'sombre')
    document.documentElement.style.colorScheme = theme === 'clair' ? 'light' : 'dark'
  }, [theme])
  const set = useCallback((t: Theme) => {
    setTheme(t)
    try {
      localStorage.setItem(KEY, t)
    } catch {
      // Private mode or blocked storage: the theme just won't be remembered.
    }
  }, [])
  return [theme, set]
}

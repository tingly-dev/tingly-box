import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
// Bundled Latin typeface (see fontSans in @tingly/ui/theme/fonts).
import '@fontsource-variable/inter/wght.css'
import './index.css'
import App from './App.tsx'
import { i18nReady } from './i18n' // Initialize i18n
import { preloadRoute } from './routes/routeChunks'
import { host } from './host'
import { desktopLogin } from './routes/desktopLogin'
import { USER_TOKEN_KEY } from './services/authState'
import { localStore } from './utils/browserStorage'
import { navigationMemory } from './routes/appRoutes'

async function enableMocking() {
  if (import.meta.env.VITE_USE_MOCK !== 'true') {
    return
  }

  const { worker } = await import('./mocks/browser')
  await worker.start({
    onUnhandledFrame: 'bypass',
  })

  // Auto-inject a mock auth token so the app skips the login screen in mock mode.
  // Only sets it if nothing is already stored (preserves any manually-set token).
  if (!localStorage.getItem('user_auth_token')) {
    localStorage.setItem('user_auth_token', 'mock-token')
  }

  // First-run guides default to off in mock mode; ?mockOnboarding=on opts a
  // given run back in. See mocks/mockConfig.ts.
  const { applyMockOnboardingOverride } = await import('./mocks/mockConfig')
  applyMockOnboardingOverride()
}

async function startup() {
  await enableMocking()
  const session = host.kind === 'desktop' ? await desktopLogin() : undefined
  if (localStore.get(USER_TOKEN_KEY)) {
    navigationMemory.restore()
    preloadRoute(window.location.pathname)
  }
  return session
}

Promise.all([startup(), i18nReady]).then(([session]) => {
  createRoot(document.getElementById('root')!).render(
    <StrictMode>
      <App session={session} />
    </StrictMode>,
  )
})

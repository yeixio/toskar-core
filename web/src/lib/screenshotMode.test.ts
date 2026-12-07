import { afterEach, describe, expect, it } from 'vitest'
import { readScreenshotLaunch, screenshotPath } from './screenshotMode'

describe('screenshotPath', () => {
  it('maps App Store screen ids onto existing routes', () => {
    expect(screenshotPath('chat')).toBe('/chat')
    expect(screenshotPath('models')).toBe('/models')
    expect(screenshotPath('computers')).toBe('/settings/computers')
    expect(screenshotPath('performance')).toBe('/settings/performance')
    expect(screenshotPath('diagnostics')).toBe('/settings/diagnostics')
    expect(screenshotPath('api-manager')).toBe('/settings/developer')
    expect(screenshotPath('automations')).toBe('/automations')
    expect(screenshotPath('automations-create')).toBe('/automations')
    expect(screenshotPath('unknown')).toBe('/chat')
  })
})

describe('readScreenshotLaunch', () => {
  const w = window as unknown as Record<string, unknown>
  afterEach(() => {
    delete w.__TOSKAR_SCREENSHOT__
    delete w.__YGGDRASIL_SCREENSHOT__
  })

  // The desktop shell sets __TOSKAR_SCREENSHOT__; one from before the
  // rename sets __YGGDRASIL_SCREENSHOT__ (#237).
  it('reads the shell’s boot setting under either name', () => {
    w.__TOSKAR_SCREENSHOT__ = { enabled: true, screen: 'models' }
    expect(readScreenshotLaunch()).toEqual({ enabled: true, screen: 'models', path: '/models' })
    delete w.__TOSKAR_SCREENSHOT__
    w.__YGGDRASIL_SCREENSHOT__ = { enabled: true, screen: 'computers' }
    expect(readScreenshotLaunch()).toEqual({ enabled: true, screen: 'computers', path: '/settings/computers' })
  })
})

describe('readScreenshotLaunch from an address', () => {
  afterEach(() => window.history.replaceState(null, '', '/'))

  // The user guide's screens have ids of their own and open on the page
  // their address names (#882); the store screens keep their routes.
  it('keeps the page for a screen it has no route for', () => {
    window.history.replaceState(null, '', '/onboarding?screenshot=1&screen=onboarding-recommend')
    expect(readScreenshotLaunch()).toEqual({ enabled: true, screen: 'onboarding-recommend', path: '/onboarding' })
    window.history.replaceState(null, '', '/models?screenshot=1&screen=computers')
    expect(readScreenshotLaunch()?.path).toBe('/settings/computers')
    window.history.replaceState(null, '', '/?screenshot=1&screen=unknown')
    expect(readScreenshotLaunch()?.path).toBe('/chat')
  })
})

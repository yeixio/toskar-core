import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { deviceLocationOn, locate, LocationProblem, positionForMessage, resetDeviceLocation, setDeviceLocationOn } from './deviceLocation'

describe('Use this device\'s location (#1310)', () => {
  let calls = 0
  beforeEach(() => {
    calls = 0
    resetDeviceLocation()
    setDeviceLocationOn(false)
    Object.defineProperty(navigator, 'geolocation', {
      configurable: true,
      value: {
        getCurrentPosition: (ok: PositionCallback) => {
          calls++
          ok({ coords: { latitude: 58.3019, longitude: -134.4197, accuracy: 35.4 } } as GeolocationPosition)
        },
      },
    })
  })
  afterEach(() => vi.useRealTimers())

  it('sends nothing while it is off', () => {
    expect(deviceLocationOn()).toBe(false)
    expect(positionForMessage()).toBeUndefined()
    expect(calls).toBe(0)
  })

  it('sends the last position once it is on, and asks again when it is old', async () => {
    vi.useFakeTimers()
    setDeviceLocationOn(true)
    await locate()
    expect(positionForMessage()).toEqual({ latitude: 58.3019, longitude: -134.4197, accuracy_m: 35 })
    expect(calls).toBe(1)
    vi.advanceTimersByTime(11 * 60_000)
    positionForMessage()
    expect(calls).toBe(2)
    setDeviceLocationOn(false)
    expect(positionForMessage()).toBeUndefined()
  })

  describe('in the desktop app (#1431)', () => {
    const shell = (DeviceLocation: () => Promise<unknown>) => {
      Object.assign(window, { go: { main: { App: { DeviceLocation } } } })
    }
    afterEach(() => {
      Reflect.deleteProperty(window, 'go')
    })

    it('asks the shell, not the web view', async () => {
      shell(() => Promise.resolve({ latitude: 1.5, longitude: -2, accuracy_m: 80 }))
      setDeviceLocationOn(true)
      await locate()
      expect(positionForMessage()).toEqual({ latitude: 1.5, longitude: -2, accuracy_m: 80 })
      expect(calls).toBe(0)
    })

    it('says why there is none, as Wails gives the reason', async () => {
      shell(() => Promise.reject('denied'))
      await expect(locate()).rejects.toEqual(new LocationProblem('denied'))
      shell(() => Promise.reject('failed'))
      await expect(locate()).rejects.toMatchObject({ why: 'failed' })
      expect(calls).toBe(0)
    })

    it('asks the web view where the shell cannot say', async () => {
      shell(() => Promise.reject('unsupported'))
      expect(await locate()).toMatchObject({ latitude: 58.3019 })
      expect(calls).toBe(1)
    })
  })
})

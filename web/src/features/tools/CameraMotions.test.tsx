import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api, cameraPictureUrl } from '@/lib/api'
import type { CameraMotion, Connector } from '@/types/api'
import { CameraMotions } from './CameraMotions'
import { ReolinkCameras } from './ReolinkCameras'

vi.mock('@/lib/api', () => ({
  api: { listCameraMotions: vi.fn(), moveCamera: vi.fn(async () => null), saveReolinkCamera: vi.fn(async () => ({})), removeReolinkCamera: vi.fn(async () => ({})) },
  cameraPictureUrl: vi.fn(async () => 'blob:now'),
}))

const driveway: CameraMotion = { device: 'camera@4', name: 'Driveway 360', pan: true, tilt: true, zoom: false, positions: [{ id: 1, name: 'Gate' }], can_save: true, follows: false }

const show = (node: React.ReactNode) =>
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>{node}</QueryClientProvider>)

describe('CameraMotions', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.stubGlobal('URL', Object.assign(URL, { revokeObjectURL: vi.fn() }))
    vi.mocked(api.listCameraMotions).mockResolvedValue([driveway])
  })

  it('takes no picture until it is opened, then a new one after each turn', async () => {
    show(<CameraMotions />)
    const title = await screen.findByText('Turn Driveway 360')
    expect(cameraPictureUrl).not.toHaveBeenCalled()
    fireEvent.click(title)
    expect(await screen.findByAltText('What Driveway 360 sees now')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Turn left' }))
    await waitFor(() => expect(api.moveCamera).toHaveBeenCalledWith({ device: 'camera@4', step: 'left' }))
    await waitFor(() => expect(cameraPictureUrl).toHaveBeenCalledTimes(2), { timeout: 3000 })
    expect(screen.queryByRole('button', { name: 'Zoom in' })).toBeNull()
  })

  it('saves a position, removes one once confirmed, and follows', async () => {
    show(<CameraMotions />)
    fireEvent.click(await screen.findByText('Turn Driveway 360'))
    fireEvent.change(await screen.findByLabelText('Name, such as Gate'), { target: { value: ' Street ' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save position' }))
    await waitFor(() => expect(api.moveCamera).toHaveBeenCalledWith({ device: 'camera@4', save: 'Street' }))
    const confirm = vi.spyOn(window, 'confirm').mockReturnValueOnce(false).mockReturnValueOnce(true)
    const forget = screen.getByRole('button', { name: 'Remove Gate' })
    await waitFor(() => expect(forget).toBeEnabled())
    fireEvent.click(forget)
    expect(api.moveCamera).toHaveBeenCalledTimes(1)
    fireEvent.click(forget)
    await waitFor(() => expect(api.moveCamera).toHaveBeenCalledWith({ device: 'camera@4', forget: 1 }))
    expect(confirm).toHaveBeenCalledTimes(2)
    const follow = screen.getByRole('switch', { name: /Follow what it sees/ })
    await waitFor(() => expect(follow).toBeEnabled())
    fireEvent.click(follow)
    await waitFor(() => expect(api.moveCamera).toHaveBeenCalledWith({ device: 'camera@4', follow: true }))
  })
})

describe('ReolinkCameras', () => {
  const service: Connector = {
    id: 'reolink', name: 'Reolink camera', description: '', scopes: '', connected: true, tools: [],
    fields: [{ key: 'url', label: 'Camera address', secret: false }, { key: 'password', label: 'Password', secret: true }],
    cameras: [{ id: 'c1', account: 'Back Yard', error: 'could not reach the camera', values: { url: 'https://192.168.1.60', password: '••••' } }],
  }

  it('adds a camera, changes one without its password, and says what is wrong', async () => {
    show(<ReolinkCameras service={service} />)
    expect(screen.getByText('Needs attention: could not reach the camera')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Change: Back Yard' }))
    fireEvent.change(screen.getByLabelText('Camera address'), { target: { value: '192.168.1.61' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(api.saveReolinkCamera).toHaveBeenCalledWith('c1', { url: '192.168.1.61' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Add another camera' }))
    fireEvent.change(await screen.findByLabelText('Camera address'), { target: { value: '192.168.1.70' } })
    fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'pw' } })
    fireEvent.click(screen.getByRole('button', { name: 'Connect' }))
    await waitFor(() => expect(api.saveReolinkCamera).toHaveBeenCalledWith(undefined, { url: '192.168.1.70', password: 'pw' }))
  })
})

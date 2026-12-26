import { create } from 'zustand'
import { persist } from 'zustand/middleware'
import { notifyDesktopTheme } from '@/lib/desktopBridge'
import { moveStored } from '@/lib/storage'

export type ThemePreference = 'light' | 'dark' | 'system'

const defaultUIState = {
  advancedMode: false,
  theme: 'dark' as ThemePreference,
  onboardingComplete: false,
  chatHistoryPinned: false,
  pinnedConversationIds: [] as string[],
  lastChat: null as LastChat | null,
  experimentalLayout: false,
  workPanelOpen: true,
  homeOrder: [] as string[],
  homeHidden: [] as string[],
}

/** The chat that was open on the Chat page, and when it was last there. */
export interface LastChat {
  id: string
  at: number
}

interface UIState {
  advancedMode: boolean
  theme: ThemePreference
  onboardingComplete: boolean
  chatHistoryPinned: boolean
  pinnedConversationIds: string[]
  /** Reopened when Chat is opened again soon after (see chat/resume.ts). */
  lastChat: LastChat | null
  setLastChat: (chat: LastChat | null) => void
  /** The experimental layout: a Home board, and Chat as a workspace. This device only. */
  experimentalLayout: boolean
  setExperimentalLayout: (enabled: boolean) => void
  /** The workspace's panel beside a chat, with its sources, files and steps. */
  workPanelOpen: boolean
  setWorkPanelOpen: (open: boolean) => void
  /** Home's modules in the person's order, and the ones they hid; a module in neither keeps its usual place. */
  homeOrder: string[]
  homeHidden: string[]
  setHomeLayout: (order: string[], hidden: string[]) => void
  setAdvancedMode: (enabled: boolean) => void
  setTheme: (theme: ThemePreference) => void
  setOnboardingComplete: (complete: boolean) => void
  setChatHistoryPinned: (pinned: boolean) => void
  togglePinnedConversation: (id: string) => void
  resetToDefaults: () => void
}

export function resolveTheme(preference: ThemePreference): 'light' | 'dark' {
  if (preference === 'system') {
    if (typeof window !== 'undefined' && window.matchMedia('(prefers-color-scheme: light)').matches) {
      return 'light'
    }
    return 'dark'
  }
  return preference
}

export function applyTheme(preference: ThemePreference) {
  if (typeof document === 'undefined') {
    return
  }
  const resolved = resolveTheme(preference)
  document.documentElement.dataset.theme = resolved
  document.documentElement.style.colorScheme = resolved
  void notifyDesktopTheme(resolved)
}

// Moved before the store reads it (#237).
moveStored('yggdrasil-ui', 'toskar-ui')

export const useUIStore = create<UIState>()(
  persist(
    (set) => ({
      ...defaultUIState,
      setAdvancedMode: (enabled) => set({ advancedMode: enabled }),
      setTheme: (theme) => {
        applyTheme(theme)
        set({ theme })
      },
      setOnboardingComplete: (complete) => set({ onboardingComplete: complete }),
      setChatHistoryPinned: (pinned) => set({ chatHistoryPinned: pinned }),
      setLastChat: (chat) => set({ lastChat: chat }),
      // A workspace starts with the chats beside the chat; Pin still turns that off.
      setExperimentalLayout: (enabled) =>
        set((state) => ({ experimentalLayout: enabled, chatHistoryPinned: enabled ? true : state.chatHistoryPinned })),
      setWorkPanelOpen: (open) => set({ workPanelOpen: open }),
      setHomeLayout: (order, hidden) => set({ homeOrder: order, homeHidden: hidden }),
      togglePinnedConversation: (id) =>
        set((state) => {
          const has = state.pinnedConversationIds.includes(id)
          return {
            pinnedConversationIds: has
              ? state.pinnedConversationIds.filter((x) => x !== id)
              : [...state.pinnedConversationIds, id],
          }
        }),
      resetToDefaults: () => {
        applyTheme(defaultUIState.theme)
        set({ ...defaultUIState })
      },
    }),
    {
      name: 'toskar-ui',
      onRehydrateStorage: () => (state) => {
        applyTheme(state?.theme ?? defaultUIState.theme)
      },
    },
  ),
)

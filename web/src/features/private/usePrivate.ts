import { useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '@/lib/api'

/** Whether private items are locked. Asking doesn't keep them unlocked. */
export function usePrivateStatus() {
  return useQuery({ queryKey: ['private-status'], queryFn: () => api.getPrivateStatus(), refetchInterval: 30_000 })
}

/**
 * The person's private items, read while they're unlocked. gcTime 0: once
 * they lock, or what shows them closes, nothing keeps them.
 */
export function usePrivateItems(enabled: boolean) {
  const queryClient = useQueryClient()
  return useQuery({
    queryKey: ['private-items'],
    enabled,
    gcTime: 0,
    retry: false,
    queryFn: async () => {
      try {
        return await api.listPrivateItems()
      } catch (error) {
        if ((error as { code?: string }).code === 'PRIVATE_LOCKED') void queryClient.invalidateQueries({ queryKey: ['private-status'] })
        throw error
      }
    },
  })
}

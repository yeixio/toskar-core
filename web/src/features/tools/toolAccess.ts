import { api } from '@/lib/api'

/** The rules for who may use each connected source (#1593, #1364); Admins only. */
export const toolAccessQuery = { queryKey: ['tool-access'], queryFn: () => api.getToolAccess(), retry: false }

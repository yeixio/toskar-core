import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate } from 'react-router-dom'
import i18n from '@/i18n'
import { LoadingSpinner } from '@/components/ui/LoadingSpinner'
import { api } from '@/lib/api'
import { displayVersion } from '@/lib/appVersion'
import {
  isDesktopShell,
  notifyDesktopBackgroundMode,
  notifyDesktopLaunchAtLogin,
  openPathInOS,
} from '@/lib/desktopBridge'
import { useUIStore } from '@/stores/uiStore'
import type { SettingsPatch, CompactAt } from '@/types/api'
import { RealmKicker } from '@/components/ui/Realm'
import { NotificationDestinations } from './NotificationDestinations'
import { UpdateCheckSetting, UpdateNotice } from './Updates'
import { DependencyList } from './Dependencies'
import { SignOutWhenUnused } from './SignOutWhenUnused'
import { AccessRecord } from './AccessRecord'
import { NothingLeaves } from './NothingLeaves'
import { WhatLeft } from './WhatLeft'
import { YourData } from './YourData'
import { ChatKeep } from './ChatKeep'
import { ChatCleanup } from './ChatCleanup'
import { ChatImport } from './ChatImport'
import { Backup } from './Backup'
import { ChatExportAll } from './ChatExportAll'
import { SharedChats } from './SharedChats'
import { YourAccount } from '@/features/people/YourAccount'
import { YourDevices } from './YourDevices'
import { useRole } from '@/lib/role'
import { Toggle } from '@/components/ui/Toggle'
import { LanguageSettings } from './LanguageSettings'
import { Personalization } from './Personalization'
import { VoicePhrases } from './VoicePhrases'
import { OwnThinkingSound } from './OwnThinkingSound'
import { OwnAvatarUpload } from './OwnAvatarUpload'
import { YggdrasilMark } from '@/components/ui/YggdrasilMark'
import { formatGigabytes, formatSize } from '@/i18n/format'
import { MainModelSelect } from './MainModelSelect'
import { AutomationDigestSetting } from './AutomationDigest'
import { ShownError, shownOr, type Shown } from '@/components/ui/ShownError'
import { VoiceSettings } from './VoiceSettings'
import { byLanguageName, languageName } from './languageNames'
import { VoicePersonas } from './VoicePersonas'
import { VoiceAvatar } from '@/features/chat/VoiceAvatar'
import { AVATARS, AVATAR_NAMES, OWN_AVATAR, isShownAvatar } from '@/features/chat/avatars'
import { answerLanguages } from '@/i18n/answerLanguages'
import { LoadError } from '@/components/ui/LoadError'
import { defaultProfileIdOf, profileName } from '@/features/profiles/profilePresentation'

/** How long models stay loaded, in minutes; 0 keeps them until stopped (#498). */
const KEEP_READY = [15, 60, 240, 0]

/** The choices, with a value set some other way (such as in an older version) kept as its own. */
function keepReadyOptions(current: number): number[] {
  if (KEEP_READY.includes(current)) return KEEP_READY
  return [...KEEP_READY.filter((m) => m !== 0), current].sort((a, b) => a - b).concat(0)
}

function keepReadyLabel(minutes: number): string {
  if (minutes === 0) return i18n.t('settings:lifecycle.keepAlways')
  if (minutes % 60 === 0) return i18n.t('settings:lifecycle.keepHours', { count: minutes / 60 })
  return i18n.t('settings:lifecycle.keepMinutes', { count: minutes })
}

function ChoiceGroup<T extends string>({
  value,
  options,
  onChange,
}: {
  value: T
  options: { id: T; label: string }[]
  onChange: (id: T) => void
}) {
  return (
    <div className="flex flex-wrap gap-2">
      {options.map((option) => {
        const active = value === option.id
        return (
          <button
            key={option.id}
            type="button"
            aria-pressed={active}
            onClick={() => onChange(option.id)}
            className={[
              'rounded-lg px-4 py-2 text-sm font-medium transition',
              // A ring as well as the fill, which is faint in light mode (#1270).
              active
                ? 'bg-primary-soft text-primary-active ring-2 ring-primary/70'
                : 'bg-raised/70 text-ink-muted hover:text-ink',
            ].join(' ')}
          >
            {option.label}
          </button>
        )
      })}
    </div>
  )
}

function PathRow({
  label,
  path,
  openLabel,
}: {
  label: string
  path?: string
  openLabel: string
}) {
  const { t } = useTranslation('settings')
  const [status, setStatus] = useState<'idle' | 'opened' | 'failed'>('idle')
  return (
    <div className="min-w-0 space-y-1.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-sm font-medium text-ink">{label}</p>
        {path ? (
          <button
            type="button"
            className="text-xs text-primary hover:underline"
            onClick={async () => {
              const ok = await openPathInOS(path)
              setStatus(ok ? 'opened' : 'failed')
              setTimeout(() => setStatus('idle'), 2000)
            }}
          >
            {status === 'opened' ? t('storage.opened') : status === 'failed' ? t('storage.copyPath') : openLabel}
          </button>
        ) : null}
      </div>
      <p className="break-anywhere font-mono text-xs text-ink-muted" title={path}>
        {path ?? t('storage.pending')}
      </p>
    </div>
  )
}

/**
 * The categories of Settings (docs/settings-inventory.md, #1374): each is its
 * own page under /settings, and without one the page shows them all.
 */
export type SettingsSection =
  | 'account'
  | 'general'
  | 'appearance'
  | 'personalization'
  | 'notifications'
  | 'voice'
  | 'models'
  | 'history'
  | 'privacy'
  | 'advanced'
  | 'about'

function isMac(): boolean {
  const ua = typeof navigator !== 'undefined' ? navigator.userAgent : ''
  return /Mac/i.test(ua)
}


/**
 * The languages voice can be told to always hear (#1405), as speech to
 * text names them: Chinese and Portuguese once each, Norwegian as no.
 */
const hearingLanguages = [
  ...new Set(answerLanguages.map((tag) => (tag === 'nb' ? 'no' : tag.split('-')[0].toLowerCase()))),
]

export function SettingsPage({ section }: { section?: SettingsSection } = {}) {
  const { t } = useTranslation('settings')
  const show = (s: SettingsSection) => section === undefined || section === s
  const groupLabel = (key: string) => (section ? null : <p className="settings-group-label">{t(key)}</p>)
  // Settings beyond the account and appearance run the computer (#203);
  // until the role is known, the Owner's view.
  const { role, atLeast } = useRole()
  const admin = role === undefined || atLeast('admin')
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const advancedMode = useUIStore((s) => s.advancedMode)
  const setAdvancedMode = useUIStore((s) => s.setAdvancedMode)
  const theme = useUIStore((s) => s.theme)
  const setTheme = useUIStore((s) => s.setTheme)
  const experimentalLayout = useUIStore((s) => s.experimentalLayout)
  const setExperimentalLayout = useUIStore((s) => s.setExperimentalLayout)
  const resetToDefaults = useUIStore((s) => s.resetToDefaults)
  const [confirmReset, setConfirmReset] = useState(false)
  const [deleteModels, setDeleteModels] = useState(false)
  const [resetError, setResetError] = useState<Shown | null>(null)
  const folderLabel = isMac() ? t('storage.showInFinder') : t('storage.openFolder')

  const settingsQuery = useQuery({
    queryKey: ['settings'],
    queryFn: () => api.getSettings(),
    retry: false,
  })

  const versionQuery = useQuery({
    queryKey: ['version'],
    queryFn: () => api.getVersion(),
    retry: false,
  })

  const updatesQuery = useQuery({
    queryKey: ['updates'],
    queryFn: () => api.getUpdates(),
    retry: false,
  })
  const updates = updatesQuery.data

  const healthQuery = useQuery({
    queryKey: ['health'],
    queryFn: () => api.getHealth(),
    retry: false,
  })

  const profilesQuery = useQuery({
    queryKey: ['profiles'],
    queryFn: () => api.getProfiles(),
    retry: false,
  })
  const scheduleQuery = useQuery({
    queryKey: ['automations'],
    queryFn: () => api.listAutomations(),
    retry: false,
  })
  const hasSchedule = (scheduleQuery.data?.length ?? 0) > 0

  useEffect(() => {
    if (settingsQuery.data?.advanced_mode != null) {
      setAdvancedMode(settingsQuery.data.advanced_mode)
    }
  }, [settingsQuery.data?.advanced_mode, setAdvancedMode])

  const patchMutation = useMutation({
    mutationFn: (patch: SettingsPatch) => api.updateSettings(patch),
    onSuccess: (settings) => {
      if (settings?.advanced_mode != null) {
        setAdvancedMode(settings.advanced_mode)
      }
      queryClient.invalidateQueries({ queryKey: ['settings'] })
      queryClient.invalidateQueries({ queryKey: ['updates'] })
      queryClient.invalidateQueries({ queryKey: ['nodes'] })
    },
  })

  const backgroundMutation = useMutation({
    mutationFn: async (enabled: boolean) => {
      const settings = await api.updateSettings({
        keep_running_in_background: enabled,
      })
      await notifyDesktopBackgroundMode(enabled)
      return settings
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['settings'] })
    },
  })

  const launchAtLoginMutation = useMutation({
    mutationFn: async (enabled: boolean) => {
      const settings = await api.updateSettings({ launch_at_login: enabled })
      await notifyDesktopLaunchAtLogin(enabled)
      return settings
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['settings'] })
    },
  })

  const resetMutation = useMutation({
    mutationFn: async () => {
      const settings = await api.resetApp({ delete_models: deleteModels })
      await notifyDesktopLaunchAtLogin(false)
      return settings
    },
    onSuccess: () => {
      resetToDefaults()
      queryClient.clear()
      navigate('/onboarding', { replace: true })
    },
    onError: (error) => {
      setConfirmReset(false)
      setResetError(shownOr(error, t('reset.failed')))
    },
  })

  const settings = settingsQuery.data
  const profiles = profilesQuery.data ?? []

  const patch = (body: SettingsPatch) => patchMutation.mutate(body)
  // The household's languages as ticked, kept while only one is: it takes
  // two to choose among (#1494).
  const [pickedAmong, setPickedAmong] = useState<string[] | null>(null)
  // Nothing saves until the settings are read, so a failed read can't
  // overwrite them with defaults (#217).
  const busy = patchMutation.isPending || !settings

  return (
    <div className="mx-auto w-full max-w-2xl min-w-0 space-y-6">
      <header className="page-header">
        {section ? null : <RealmKicker />}
        <h1 className="page-title">{section ? t(`sections.${section}`) : t('page.title')}</h1>
        {section ? null : <p className="page-subtitle">{t('page.subtitle')}</p>}
      </header>

      {show('account') ? (
        <>
          <YourAccount />
          <YourDevices />
        </>
      ) : null}

      {admin && settingsQuery.isError ? (
        <LoadError error={settingsQuery.error} onRetry={() => void settingsQuery.refetch()} retrying={settingsQuery.isFetching} />
      ) : (settingsQuery.isLoading || versionQuery.isLoading) ? (
        <LoadingSpinner label={t('page.loading')} />
      ) : null}

      <div className="settings-group">
        {groupLabel('groups.general')}
        {show('appearance') ? (
        <section className="card space-y-4">
          <div>
            <h2 className="section-title">{t('appearance.title')}</h2>
            <p className="mt-1 text-sm text-ink-muted">{t('appearance.description')}</p>
          </div>
          <ChoiceGroup
            value={theme}
            onChange={setTheme}
            options={[
              { id: 'dark', label: t('appearance.dark') },
              { id: 'light', label: t('appearance.light') },
              { id: 'system', label: t('appearance.system') },
            ]}
          />
          {/* The Home board and the chat workspace, to try (see features/home and chat/ChatWorkPanel). */}
          <div className="flex items-start justify-between gap-4 border-t border-line/50 pt-4">
            <div>
              <h3 className="text-sm font-semibold text-ink">{t('appearance.experimental')}</h3>
              <p className="mt-1 text-sm text-ink-muted">{t('appearance.experimentalHint')}</p>
            </div>
            <Toggle label={t('appearance.experimental')} checked={experimentalLayout} onChange={() => setExperimentalLayout(!experimentalLayout)} />
          </div>
        </section>
        ) : null}

        {/* Each person's own (#206). */}
        {show('general') ? <LanguageSettings /> : null}
        {show('personalization') ? <Personalization /> : null}
        {show('personalization') && admin && settings ? (
          <section className="card space-y-4">
            <div className="flex items-start justify-between gap-4">
              <div>
                <h2 className="section-title">{t('history.suggestModels')}</h2>
                <p className="mt-1 text-sm text-ink-muted">{t('history.suggestModelsHint')}</p>
              </div>
              <Toggle
                label={t('history.suggestModels')}
                checked={settings?.suggest_models ?? true}
                disabled={busy}
                onChange={() =>
                  void api
                    .setMyPreferences({ suggest_models: !(settings?.suggest_models ?? true) })
                    .then(() => queryClient.invalidateQueries({ queryKey: ['settings'] }))
                }
              />
            </div>
          </section>
        ) : null}

        {show('general') && admin && settings ? (
          <>

            <section className="card space-y-4">
              <div className="flex items-start justify-between gap-4">
                <div>
                  <h2 className="section-title">{t('background.title')}</h2>
                  <p className="mt-1 text-sm text-ink-muted">{t('background.description')}</p>
                  {hasSchedule && !(settings?.keep_running_in_background ?? false) ? (
                    <p className="mt-2 text-sm text-warning" role="note">
                      {t('background.schedulesNeedIt')}
                    </p>
                  ) : null}
                </div>
                <Toggle
                  label={t('background.title')}
                  checked={settings?.keep_running_in_background ?? false}
                  disabled={backgroundMutation.isPending || busy}
                  onChange={() =>
                    backgroundMutation.mutate(!(settings?.keep_running_in_background ?? false))
                  }
                />
              </div>
            </section>

            {isDesktopShell() && (
              <section className="card space-y-4">
                <div className="flex items-start justify-between gap-4">
                  <div>
                    <h2 className="section-title">{t('launchAtLogin.title')}</h2>
                    <p className="mt-1 text-sm text-ink-muted">{t('launchAtLogin.description')}</p>
                  </div>
                  <Toggle
                    label={t('launchAtLogin.title')}
                    checked={settings?.launch_at_login ?? false}
                    disabled={launchAtLoginMutation.isPending || busy}
                    onChange={() =>
                      launchAtLoginMutation.mutate(!(settings?.launch_at_login ?? false))
                    }
                  />
                </div>
              </section>
            )}
          </>
        ) : null}
      </div>

      {/* A Member has their own part of Notifications and Voice (#1391). */}
      {settings && (admin || section === 'notifications' || section === 'voice') ? (
        <>
          <div className="settings-group">
            {groupLabel('groups.ai')}
            {show('models') ? (
            <>
            <section className="card space-y-4">
              <div>
                <h2 id="default-profile-title" className="section-title">{t('defaultProfile.title')}</h2>
                <p className="mt-1 text-sm text-ink-muted">{t('defaultProfile.description')}</p>
              </div>
              <select
                className="field w-full"
                aria-labelledby="default-profile-title"
                value={defaultProfileIdOf(settings?.default_profile_id, profiles)}
                disabled={busy}
                onChange={(e) => patch({ default_profile_id: e.target.value })}
              >
                {profiles.map((p) => (
                  <option key={p.id} value={p.id}>
                    {profileName(p)}
                  </option>
                ))}
              </select>
            </section>

            <section className="card space-y-4">
              <div>
                <h2 className="section-title">{t('runOn.title')}</h2>
                <p className="mt-1 text-sm text-ink-muted">{t('runOn.description')}</p>
              </div>
              <ChoiceGroup
                value={(settings?.default_execution ?? 'automatic') as 'automatic' | 'local' | 'ask'}
                onChange={(id) => patch({ default_execution: id })}
                options={[
                  { id: 'automatic', label: t('runOn.automatic') },
                  { id: 'local', label: t('runOn.local') },
                  { id: 'ask', label: t('runOn.ask') },
                ]}
              />
            </section>

            <section id="model-lifecycle" className="card space-y-4">
              <div>
                <h2 className="section-title">{t('lifecycle.title')}</h2>
                <p className="mt-1 text-sm text-ink-muted">{t('lifecycle.description')}</p>
              </div>
              <ChoiceGroup
                value={(settings?.model_lifecycle ?? 'automatic') as 'automatic' | 'manual'}
                onChange={(id) => patch({ model_lifecycle: id })}
                options={[
                  { id: 'automatic', label: t('lifecycle.automatic') },
                  { id: 'manual', label: t('lifecycle.manual') },
                ]}
              />
              {(settings?.model_lifecycle ?? 'automatic') === 'automatic' && (
                <div className="space-y-2">
                  <div>
                    <p className="text-sm font-medium text-ink">{t('lifecycle.mainModel')}</p>
                    <p className="mt-0.5 text-xs text-ink-faint">
                      {settings?.main_model
                        ? t('lifecycle.mainModelHintNamed', { model: settings.main_model.name, size: formatSize(settings.main_model.memory_bytes) })
                        : t('lifecycle.mainModelHint')}
                    </p>
                  </div>
                  <MainModelSelect main={settings?.main_model} disabled={busy} onChange={(id) => patch({ main_chat_model: id })} />
                  <ChoiceGroup
                    value={(settings?.main_model_ready || 'managed') as 'always' | 'managed'}
                    onChange={(id) => patch({ main_model_ready: id })}
                    options={[
                      { id: 'always', label: t('lifecycle.mainAlways') },
                      { id: 'managed', label: t('lifecycle.mainManaged') },
                    ]}
                  />
                </div>
              )}
              {(settings?.model_lifecycle ?? 'automatic') === 'automatic' && (
                <div className="space-y-2">
                  <div>
                    <p className="text-sm font-medium text-ink">{t('lifecycle.keepReady')}</p>
                    <p className="mt-0.5 text-xs text-ink-faint">{t('lifecycle.keepReadyHint')}</p>
                  </div>
                  <ChoiceGroup
                    value={String(settings?.idle_unload_minutes ?? 15)}
                    onChange={(id) => patch({ idle_unload_minutes: Number(id) })}
                    options={keepReadyOptions(settings?.idle_unload_minutes ?? 15).map((minutes) => ({
                      id: String(minutes),
                      label: keepReadyLabel(minutes),
                    }))}
                  />
                </div>
              )}
              {settings?.step_aside_available ? (
                <div className="flex items-start justify-between gap-4 border-t border-line pt-4">
                  <div>
                    <p className="text-sm font-medium text-ink">{t('lifecycle.stepAside')}</p>
                    <p className="mt-0.5 text-xs text-ink-faint">{t('lifecycle.stepAsideHint')}</p>
                  </div>
                  <Toggle
                    label={t('lifecycle.stepAside')}
                    checked={settings.step_aside ?? true}
                    disabled={busy}
                    onChange={() => patch({ step_aside: !(settings.step_aside ?? true) })}
                  />
                </div>
              ) : null}
            </section>

            <section className="card space-y-4">
              <div>
                <h2 className="section-title">{t('downloads.title')}</h2>
                <p className="mt-1 text-sm text-ink-muted">{t('downloads.description')}</p>
              </div>
              <ChoiceGroup
                value={(settings?.download_behavior ?? 'ask') as 'ask' | 'automatic'}
                onChange={(id) => patch({ download_behavior: id })}
                options={[
                  { id: 'ask', label: t('downloads.ask') },
                  { id: 'automatic', label: t('downloads.automatic') },
                ]}
              />
              <div className="flex items-start justify-between gap-4 border-t border-line pt-4">
                <div>
                  <p className="text-sm font-medium text-ink">{t('downloads.nearby')}</p>
                  <p className="mt-0.5 text-xs text-ink-faint">{t('downloads.nearbyHint')}</p>
                </div>
                <Toggle
                  label={t('downloads.nearby')}
                  checked={settings?.nearby_downloads ?? true}
                  disabled={busy}
                  onChange={() => patch({ nearby_downloads: !(settings?.nearby_downloads ?? true) })}
                />
              </div>
            </section>

            </>
            ) : null}

            {show('voice') && admin ? <VoiceSettings /> : null}
            {show('voice') && !admin ? (
              <section className="card space-y-4">
                <VoicePersonas />
                <p className="text-sm text-ink-muted">{t('voice.memberNote')}</p>
              </section>
            ) : null}
            {show('voice') && settings ? (
              <section className="card space-y-4">
                <div className="flex items-start justify-between gap-4">
                  <div>
                    <h2 className="section-title">{t('voice.thinkingSound')}</h2>
                    <p className="mt-1 text-sm text-ink-muted">{t('voice.thinkingSoundHint')}</p>
                  </div>
                  <Toggle
                    label={t('voice.thinkingSound')}
                    checked={settings.thinking_sound ?? true}
                    disabled={busy}
                    onChange={() =>
                      void api
                        .setMyPreferences({ thinking_sound: !(settings.thinking_sound ?? true) })
                        .then(() => queryClient.invalidateQueries({ queryKey: ['settings'] }))
                    }
                  />
                </div>
                {(settings.thinking_sound ?? true) ? <OwnThinkingSound has={settings.own_thinking_sound ?? false} /> : null}
                <div className="flex flex-wrap items-center gap-4 border-t border-line pt-4">
                  <div className="min-w-0 flex-1">
                    <label htmlFor="voice-avatar" className="section-title">
                      {t('voice.avatar')}
                    </label>
                    <p className="mt-1 text-sm text-ink-muted">{t('voice.avatarHint')}</p>
                    <select
                      id="voice-avatar"
                      className="field mt-2 w-full max-w-xs"
                      value={isShownAvatar(settings.voice_avatar) ? settings.voice_avatar : 'none'}
                      disabled={busy}
                      onChange={(e) =>
                        void api.setMyPreferences({ voice_avatar: e.target.value }).then(() => queryClient.invalidateQueries({ queryKey: ['settings'] }))
                      }
                    >
                      <option value="none">{t('voice.avatarOff')}</option>
                      {AVATARS.map((id) => (
                        <option key={id} value={id}>
                          {AVATAR_NAMES[id]}
                        </option>
                      ))}
                      {settings.own_avatar ? <option value={OWN_AVATAR}>{t('voice.ownAvatar.option')}</option> : null}
                    </select>
                  </div>
                  {isShownAvatar(settings.voice_avatar) ? <VoiceAvatar key={settings.voice_avatar} character={settings.voice_avatar} status="listening" size={80} /> : null}
                </div>
                {admin || (settings.avatar_uploads ?? true) ? <OwnAvatarUpload has={settings.own_avatar ?? false} /> : null}
                <VoicePhrases value={settings.voice_fillers} />
              </section>
            ) : null}
            {show('voice') && admin && settings ? (
              <section className="card space-y-3">
                <div>
                  <h2 className="section-title">{t('voice.hearing')}</h2>
                  <p className="mt-1 text-sm text-ink-muted">{t('voice.hearingHint')}</p>
                </div>
                <ChoiceGroup
                  value={(settings.voice_hearing ?? 'fast') as 'fast' | 'accurate'}
                  onChange={(id) => patch({ voice_hearing: id })}
                  options={[
                    { id: 'fast', label: t('voice.hearingFast') },
                    { id: 'accurate', label: t('voice.hearingAccurate') },
                  ]}
                />
                <label className="block text-sm">
                  <span className="font-medium text-ink">{t('voice.language')}</span>
                  <span className="mt-1 block text-ink-muted">{t('voice.languageHint')}</span>
                  <select
                    className="field mt-2 w-full"
                    value={settings.voice_language ?? ''}
                    disabled={busy}
                    onChange={(e) => patch({ voice_language: e.target.value })}
                  >
                    <option value="">{t('voice.languageDetect')}</option>
                    {byLanguageName(hearingLanguages).map((code) => (
                      <option key={code} value={code}>
                        {languageName(code)}
                      </option>
                    ))}
                  </select>
                </label>
                {!settings.voice_language && (
                  <fieldset className="text-sm" disabled={busy}>
                    <legend className="font-medium text-ink">{t('voice.languagesAmong')}</legend>
                    <span className="mt-1 block text-ink-muted">{t('voice.languagesAmongHint')}</span>
                    <div className="mt-2 grid grid-cols-2 gap-x-4 gap-y-1 sm:grid-cols-3">
                      {byLanguageName(hearingLanguages).map((code) => {
                        const among = pickedAmong ?? (settings.voice_languages ?? '').split(',').filter(Boolean)
                        return (
                          <label key={code} className="flex items-center gap-2">
                            <input
                              type="checkbox"
                              checked={among.includes(code)}
                              onChange={(e) => {
                                const next = e.target.checked ? [...among, code] : among.filter((c) => c !== code)
                                // One language alone is "Language voice hears"; it takes two to choose among.
                                patch({ voice_languages: next.length >= 2 ? next.join(',') : '' })
                                setPickedAmong(next)
                              }}
                            />
                            <span>{languageName(code)}</span>
                          </label>
                        )
                      })}
                    </div>
                  </fieldset>
                )}
                <div className="flex items-start justify-between gap-4 border-t border-line pt-3">
                  <div>
                    <span className="block text-sm font-medium text-ink">{t('voice.smartTurn')}</span>
                    <span className="mt-1 block text-sm text-ink-muted">{t('voice.smartTurnHint')}</span>
                  </div>
                  <Toggle
                    label={t('voice.smartTurn')}
                    checked={settings.voice_smart_turn ?? false}
                    disabled={busy}
                    onChange={() => patch({ voice_smart_turn: !(settings.voice_smart_turn ?? false) })}
                  />
                </div>
                <div className="flex items-start justify-between gap-4 border-t border-line pt-3">
                  <div>
                    <span className="block text-sm font-medium text-ink">{t('voice.avatarUploads')}</span>
                    <span className="mt-1 block text-sm text-ink-muted">{t('voice.avatarUploadsHint')}</span>
                  </div>
                  <Toggle
                    label={t('voice.avatarUploads')}
                    checked={settings.avatar_uploads ?? true}
                    disabled={busy}
                    onChange={() => patch({ avatar_uploads: !(settings.avatar_uploads ?? true) })}
                  />
                </div>
              </section>
            ) : null}

            {show('advanced') ? (
            <section className="card space-y-4">
              <div className="flex items-start justify-between gap-4">
                <div>
                  <h2 className="section-title">{t('advanced.title')}</h2>
                  <p className="mt-1 text-sm text-ink-muted">{t('advanced.description')}</p>
                </div>
                <Toggle
                  label={t('advanced.title')}
                  checked={advancedMode}
                  disabled={busy}
                  onChange={() => {
                    const next = !advancedMode
                    setAdvancedMode(next)
                    patch({ advanced_mode: next })
                  }}
                />
              </div>
            </section>
            ) : null}
          </div>

          {show('notifications') ? (
          <div className="settings-group">
            {groupLabel('groups.notifications')}
            <section className="card space-y-4">
              <div>
                <h2 className="section-title">{t('notifications.title')}</h2>
                <p className="mt-1 text-sm text-ink-muted">{t('notifications.description')}</p>
              </div>
              <div className="flex items-start justify-between gap-4">
                <div>
                  <p className="text-sm font-medium text-ink">{t('notifications.taskFinish')}</p>
                  <p className="mt-1 text-xs text-ink-muted">{t('notifications.taskFinishHint')}</p>
                </div>
                <Toggle
                  label={t('notifications.taskFinish')}
                  checked={settings?.notify_task_finish ?? true}
                  disabled={busy}
                  onChange={() =>
                    void api
                      .setMyPreferences({ notify_task_finish: !(settings?.notify_task_finish ?? true) })
                      .then(() => queryClient.invalidateQueries({ queryKey: ['settings'] }))
                  }
                />
              </div>
              {admin ? (
              <>
              <div className="flex items-start justify-between gap-4">
                <div>
                  <p className="text-sm font-medium text-ink">{t('notifications.peerOffline')}</p>
                </div>
                <Toggle
                  label={t('notifications.peerOffline')}
                  checked={settings?.notify_peer_offline ?? true}
                  disabled={busy}
                  onChange={() =>
                    patch({ notify_peer_offline: !(settings?.notify_peer_offline ?? true) })
                  }
                />
              </div>
              <div className="flex items-start justify-between gap-4">
                <div>
                  <p className="text-sm font-medium text-ink">{t('notifications.newerModels')}</p>
                  <p className="mt-1 text-xs text-ink-muted">{t('notifications.newerModelsHint')}</p>
                </div>
                <Toggle
                  label={t('notifications.newerModels')}
                  checked={settings?.notify_newer_models ?? true}
                  disabled={busy}
                  onChange={() =>
                    patch({ notify_newer_models: !(settings?.notify_newer_models ?? true) })
                  }
                />
              </div>
              <AutomationDigestSetting value={settings?.automation_digest ?? ''} disabled={busy} onChange={patch} />
              </>
              ) : (
                <p className="text-sm text-ink-muted">{t('notifications.memberNote')}</p>
              )}
            </section>
            {admin ? <NotificationDestinations /> : null}
          </div>
          ) : null}

          <div className="settings-group">
            {groupLabel('groups.privacy')}
            {show('privacy') ? (
            <>
            <YourData />
            <NothingLeaves />
            <WhatLeft />
            <AccessRecord />
            <SignOutWhenUnused />
            <section className="card space-y-4">
              <div>
                <h2 className="section-title">{t('toolPermissions.title')}</h2>
                <p className="mt-1 text-sm text-ink-muted">{t('toolPermissions.description')}</p>
              </div>
              {(
                [
                  { key: 'tool_terminal' as const, label: t('toolPermissions.terminal') },
                  { key: 'tool_file_writes' as const, label: t('toolPermissions.fileWrites') },
                  { key: 'tool_git' as const, label: t('toolPermissions.git') },
                ] as const
              ).map((row) => {
                const value = (settings?.[row.key] ?? 'ask') as string
                return (
                  <label key={row.key} className="block text-sm">
                    <span className="text-ink-muted">{row.label}</span>
                    <select
                      className="field mt-1 w-full"
                      value={value}
                      disabled={busy}
                      onChange={(e) => patch({ [row.key]: e.target.value } as SettingsPatch)}
                    >
                      <option value="ask">{t('toolPermissions.ask')}</option>
                      <option value="allow-for-session">{t('toolPermissions.allowSession')}</option>
                      <option value="allow">{t('toolPermissions.allow')}</option>
                      <option value="deny">{t('toolPermissions.deny')}</option>
                    </select>
                  </label>
                )
              })}
            </section>

            </>
            ) : null}

            {show('history') ? (
            <section className="card space-y-4">
              <div>
                <h2 className="section-title">{t('history.title')}</h2>
                <p className="mt-1 text-sm text-ink-muted">{t('history.description')}</p>
              </div>
              <div className="flex items-start justify-between gap-4">
                <p className="text-sm font-medium text-ink">{t('history.saveChats')}</p>
                <Toggle
                  label={t('history.saveChats')}
                  checked={settings?.save_chat_history ?? true}
                  disabled={busy}
                  onChange={() =>
                    patch({ save_chat_history: !(settings?.save_chat_history ?? true) })
                  }
                />
              </div>
              <div className="flex items-start justify-between gap-4">
                <p className="text-sm font-medium text-ink">{t('history.saveTasks')}</p>
                <Toggle
                  label={t('history.saveTasks')}
                  checked={settings?.save_task_history ?? true}
                  disabled={busy}
                  onChange={() =>
                    patch({ save_task_history: !(settings?.save_task_history ?? true) })
                  }
                />
              </div>
              <label className="block text-sm">
                <span className="font-medium text-ink">{t('history.compactAt')}</span>
                <span className="mt-0.5 block text-ink-muted">{t('history.compactAtHint')}</span>
                <select
                  className="field mt-1 w-full"
                  value={settings?.compact_at ?? 'normal'}
                  disabled={busy}
                  onChange={(e) => patch({ compact_at: e.target.value as CompactAt })}
                >
                  <option value="early">{t('history.compactEarly')}</option>
                  <option value="normal">{t('history.compactNormal')}</option>
                  <option value="late">{t('history.compactLate')}</option>
                </select>
              </label>
              {admin && settings?.chat_keep_days !== undefined ? <ChatKeep days={settings.chat_keep_days} from={settings.chat_keep_from} /> : null}
              <SharedChats />
              <ChatCleanup />
              <ChatImport />
              <ChatExportAll />
              {admin ? <Backup /> : null}
            </section>
            ) : null}

            {show('models') ? (
            <MovedSetting title={t('ratings.title')} text={t('ratings.moved')} to="/models" link={t('ratings.open')} />
            ) : null}

            {show('privacy') ? (
            <>
            <MovedSetting title={t('news.title')} text={t('news.moved')} to="/news" link={t('news.open')} />

            <section className="card space-y-4">
              <div>
                <h2 className="section-title">{t('links.title')}</h2>
                <p className="mt-1 text-sm text-ink-muted">{t('links.description')}</p>
              </div>
              <div className="flex items-start justify-between gap-4">
                <div>
                  <p className="text-sm font-medium text-ink">{t('links.check')}</p>
                  <p className="mt-1 text-xs text-ink-muted">{t('links.checkHint')}</p>
                </div>
                <Toggle
                  label={t('links.check')}
                  checked={settings?.check_links ?? false}
                  disabled={busy}
                  onChange={() => patch({ check_links: !(settings?.check_links ?? false) })}
                />
              </div>
            </section>

            <section className="card space-y-4">
              <div>
                <h2 className="section-title">{t('reports.title')}</h2>
                <p className="mt-1 text-sm text-ink-muted">{t('reports.description')}</p>
              </div>
              <div className="flex items-start justify-between gap-4">
                <div>
                  <p className="text-sm font-medium text-ink">{t('reports.send')}</p>
                  <p className="mt-1 text-xs text-ink-muted">{t('reports.sendHint')}</p>
                </div>
                <Toggle
                  label={t('reports.send')}
                  checked={settings?.problem_reports ?? false}
                  disabled={busy}
                  onChange={() => patch({ problem_reports: !(settings?.problem_reports ?? false) })}
                />
              </div>
            </section>
            </>
            ) : null}
          </div>

          {show('models') ? (
          <div className="settings-group">
            {groupLabel('groups.storage')}
            <section className="card space-y-4">
              <h2 className="section-title">{t('storage.folders')}</h2>
              <div className="space-y-4">
                <PathRow label={t('storage.data')} path={settings?.data_dir} openLabel={folderLabel} />
                <PathRow label={t('storage.models')} path={settings?.models_dir} openLabel={folderLabel} />
                {advancedMode && (
                  <>
                    <PathRow
                      label={t('storage.runtimes')}
                      path={settings?.runtimes_dir}
                      openLabel={folderLabel}
                    />
                    <PathRow label={t('storage.logs')} path={settings?.logs_dir} openLabel={folderLabel} />
                  </>
                )}
              </div>
            </section>

            <section className="card space-y-4">
              <div>
                <h2 className="section-title">{t('storage.limit')}</h2>
                <p className="mt-1 text-sm text-ink-muted">{t('storage.limitDescription')}</p>
              </div>
              <ChoiceGroup
                value={String(settings?.model_storage_limit_gb ?? 0)}
                onChange={(id) => patch({ model_storage_limit_gb: Number(id) })}
                options={[
                  { id: '0', label: t('storage.unlimited') },
                  { id: '50', label: formatGigabytes(50) },
                  { id: '100', label: formatGigabytes(100) },
                  { id: '250', label: formatGigabytes(250) },
                ]}
              />
            </section>
          </div>
          ) : null}

          {show('about') ? (
          <div className="settings-group">
            {groupLabel('groups.about')}
            <section className="card space-y-4">
              <div className="flex items-center gap-4">
                <YggdrasilMark size={72} lore />
                <div className="min-w-0">
                  <p className="font-display text-xl font-semibold tracking-tight text-ink">
                    Toskar
                  </p>
                  <p className="mt-0.5 text-sm text-ink-muted">{t('about.tagline')}</p>
                  <p className="mt-2 text-sm font-medium text-ink">
                    {displayVersion(versionQuery.data?.version ?? healthQuery.data?.version) ||
                      t('about.versionUnavailable')}
                  </p>
                  <UpdateNotice updates={updates} />
                  {versionQuery.data?.commit &&
                  versionQuery.data.commit !== 'unknown' &&
                  versionQuery.data.commit.trim() !== '' ? (
                    <p className="mt-0.5 font-mono text-xs text-ink-faint">
                      {t('about.build', { commit: versionQuery.data.commit.slice(0, 7) })}
                    </p>
                  ) : null}
                  {versionQuery.data?.source ? (
                    <p className="mt-2 text-sm">
                      <a
                        href={versionQuery.data.source}
                        target="_blank"
                        rel="noopener noreferrer"
                        className="text-primary underline-offset-2 hover:underline"
                      >
                        {t('about.source')}
                      </a>
                      {versionQuery.data.license ? (
                        <span className="text-ink-muted"> · {versionQuery.data.license}</span>
                      ) : null}
                    </p>
                  ) : null}
                </div>
              </div>
              <dl className="space-y-3 border-t border-line/50 pt-4 text-sm">
                <div>
                  <dt className="text-xs uppercase tracking-wide text-ink-faint">{t('about.thisComputer')}</dt>
                  <dd className="font-medium text-ink">{settings?.node_name ?? t('about.unavailable')}</dd>
                </div>
                <div>
                  <dt className="text-xs uppercase tracking-wide text-ink-faint">{t('about.service')}</dt>
                  <dd className="font-medium capitalize text-ink">
                    {healthQuery.data?.status === 'ok' ? t('about.running') : (healthQuery.data?.status ?? t('about.unavailable'))}
                  </dd>
                </div>
              </dl>
              <UpdateCheckSetting
                updates={updates}
                checked={settings?.update_check ?? true}
                disabled={busy}
                onToggle={() => patch({ update_check: !(settings?.update_check ?? true) })}
              />
              {admin ? (
                <DependencyList
                  checked={settings?.dependency_updates ?? true}
                  disabled={busy}
                  onToggle={() => patch({ dependency_updates: !(settings?.dependency_updates ?? true) })}
                />
              ) : null}
              <Link to="/settings/diagnostics" className="btn-secondary inline-block">
                {t('about.diagnostics')}
              </Link>
            </section>
          </div>
          ) : null}

          {show('advanced') ? (
          <div className="settings-group">
            {groupLabel('groups.danger')}
            <section className="card space-y-4">
              <div>
                <h2 className="section-title text-danger">{t('reset.title')}</h2>
                <p className="mt-1 text-sm text-ink-muted">{t('reset.description')}</p>
              </div>

              {resetError && <ShownError {...resetError} className="rounded-lg bg-danger/10 px-4 py-3 text-sm text-danger" />}

              {!confirmReset ? (
                <button
                  type="button"
                  className="btn-danger"
                  onClick={() => {
                    setResetError(null)
                    setDeleteModels(false)
                    setConfirmReset(true)
                  }}
                >
                  {t('reset.button')}
                </button>
              ) : (
                <div className="space-y-3 rounded-xl bg-danger/10 p-4">
                  <p className="text-sm text-danger">{deleteModels ? t('reset.warningDelete') : t('reset.warningKeep')}</p>
                  <label className="flex items-start gap-2 text-sm text-ink">
                    <input
                      type="checkbox"
                      className="mt-0.5 rounded border-line"
                      checked={deleteModels}
                      onChange={(e) => setDeleteModels(e.target.checked)}
                    />
                    <span>{t('reset.deleteModels')}</span>
                  </label>
                  <div className="flex flex-wrap gap-2">
                    <button
                      type="button"
                      className="rounded-lg bg-danger px-4 py-2 text-sm font-medium text-[#EEF2F6] transition hover:bg-danger/90 disabled:opacity-50"
                      disabled={resetMutation.isPending}
                      onClick={() => resetMutation.mutate()}
                    >
                      {resetMutation.isPending ? t('reset.resetting') : t('reset.confirm')}
                    </button>
                    <button
                      type="button"
                      className="btn-secondary"
                      disabled={resetMutation.isPending}
                      onClick={() => setConfirmReset(false)}
                    >
                      {t('reset.cancel')}
                    </button>
                  </div>
                </div>
              )}
            </section>
          </div>
          ) : null}
        </>
      ) : admin || section ? null : (
        <p className="text-sm text-ink-muted">{t('page.adminsOnly')}</p>
      )}
    </div>
  )
}

/** A setting that lives on the page it changes now (#1391), so Settings' search still finds it. */
function MovedSetting({ title, text, to, link }: { title: string; text: string; to: string; link: string }) {
  return (
    <section className="card flex flex-wrap items-center justify-between gap-3">
      <div className="min-w-0">
        <h2 className="section-title">{title}</h2>
        <p className="mt-1 text-sm text-ink-muted">{text}</p>
      </div>
      <Link to={to} className="btn-secondary btn-sm">
        {link}
      </Link>
    </section>
  )
}

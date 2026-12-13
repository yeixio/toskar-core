import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { api } from "@/lib/api";
import { formatDateTime } from "@/i18n/format";
import { formatBytes } from "@/lib/format";
import { ShownError, shownError } from "@/components/ui/ShownError";
import { FolderPicker } from "@/components/FolderPicker";
import type { BackupSchedule } from "@/types/api";
import { RestoreBackup } from "./RestoreBackup";

/**
 * Backup (#1360): chats, projects, memories, people, settings and the
 * secrets folder, written to a folder on a schedule and encrypted with a
 * passphrase. Models are left out: they can be downloaded again. Restoring
 * is RestoreBackup below, or `toskarctl restore` while Toskar is stopped.
 */
export function Backup() {
  const { t } = useTranslation("settings");
  const queryClient = useQueryClient();
  const status = useQuery({
    queryKey: ["backup"],
    queryFn: () => api.getBackup(),
    retry: false,
    refetchInterval: (q) => (q.state.data?.running ? 2000 : false),
  });
  const [folder, setFolder] = useState("");
  const [schedule, setSchedule] = useState<BackupSchedule>("off");
  const [keep, setKeep] = useState(7);
  const [passphrase, setPassphrase] = useState("");
  const [saved, setSaved] = useState(false);
  const [picking, setPicking] = useState(false);
  const data = status.data;

  useEffect(() => {
    if (!data) return;
    setFolder(data.folder === data.default_folder ? "" : data.folder);
    setSchedule(data.schedule);
    setKeep(data.keep);
  }, [data]);

  const save = useMutation({
    mutationFn: () =>
      api.setBackup({
        folder,
        schedule,
        keep,
        passphrase: passphrase || undefined,
      }),
    onSuccess: (s) => {
      setPassphrase("");
      setSaved(true);
      queryClient.setQueryData(["backup"], s);
    },
  });
  const run = useMutation({
    mutationFn: () => api.runBackup(),
    onSuccess: (s) => queryClient.setQueryData(["backup"], s),
  });

  if (status.error) {
    return (
      <ShownError
        {...shownError(status.error)}
        className="text-xs text-danger"
      />
    );
  }
  if (!data) return null;
  const latest = data.backups[0];

  return (
    <div className="space-y-3 border-t border-line/50 pt-4">
      <div>
        <p className="text-sm font-medium text-ink">{t("backup.title")}</p>
        <p className="mt-1 text-xs text-ink-muted">{t("backup.hint")}</p>
      </div>
      <label className="block text-sm">
        <span className="font-medium text-ink">{t("backup.folder")}</span>
        <span className="mt-0.5 block text-xs text-ink-muted">
          {t("backup.folderHint")}
        </span>
        <span className="mt-1 flex gap-2">
          <input
            className="field w-full"
            value={folder}
            placeholder={data.default_folder}
            onChange={(e) => {
              setFolder(e.target.value);
              setSaved(false);
            }}
          />
          <button
            type="button"
            className="btn-secondary btn-sm shrink-0"
            onClick={() => setPicking(true)}
          >
            {t("backup.choose")}
          </button>
        </span>
      </label>
      {picking && (
        <FolderPicker
          start={folder || data.folder}
          onClose={() => setPicking(false)}
          onChoose={(path) => {
            setFolder(path === data.default_folder ? "" : path);
            setSaved(false);
            setPicking(false);
          }}
        />
      )}
      <div className="flex flex-wrap gap-4">
        <label className="block text-sm">
          <span className="font-medium text-ink">{t("backup.schedule")}</span>
          <select
            className="field mt-1"
            value={schedule}
            onChange={(e) => {
              setSchedule(e.target.value as BackupSchedule);
              setSaved(false);
            }}
          >
            <option value="off">{t("backup.off")}</option>
            <option value="daily">{t("backup.daily")}</option>
            <option value="weekly">{t("backup.weekly")}</option>
          </select>
        </label>
        <label className="block text-sm">
          <span className="font-medium text-ink">{t("backup.keep")}</span>
          <input
            type="number"
            min={1}
            max={365}
            className="field mt-1 w-24"
            value={keep}
            onChange={(e) => {
              setKeep(Number(e.target.value) || 1);
              setSaved(false);
            }}
          />
        </label>
      </div>
      <label className="block text-sm">
        <span className="font-medium text-ink">{t("backup.passphrase")}</span>
        <span className="mt-0.5 block text-xs text-ink-muted">
          {data.has_passphrase
            ? t("backup.passphraseSet")
            : t("backup.passphraseHint")}
        </span>
        <input
          type="password"
          autoComplete="new-password"
          className="field mt-1 w-full"
          value={passphrase}
          onChange={(e) => {
            setPassphrase(e.target.value);
            setSaved(false);
          }}
        />
      </label>
      <div className="flex flex-wrap items-center gap-3">
        <button
          type="button"
          className="btn-secondary"
          disabled={save.isPending}
          onClick={() => save.mutate()}
        >
          {t("backup.save")}
        </button>
        <button
          type="button"
          className="btn-primary"
          disabled={!data.has_passphrase || data.running || run.isPending}
          onClick={() => run.mutate()}
        >
          {data.running ? t("backup.running") : t("backup.now")}
        </button>
        {saved ? (
          <span className="text-xs text-ink-muted">{t("backup.saved")}</span>
        ) : null}
      </div>
      {save.error ? (
        <ShownError
          {...shownError(save.error)}
          className="text-xs text-danger"
        />
      ) : null}
      {run.error ? (
        <ShownError
          {...shownError(run.error)}
          className="text-xs text-danger"
        />
      ) : null}
      {data.same_disk ? (
        <p className="text-xs text-warning">{t("backup.sameDisk")}</p>
      ) : null}
      {data.last_error ? (
        <p className="text-xs text-danger">
          {t("backup.failed", {
            date: formatDateTime(data.last_error_at ?? ""),
            error: data.last_error,
          })}
        </p>
      ) : null}
      <p className="text-xs text-ink-muted">
        {latest
          ? t("backup.last", {
              date: formatDateTime(latest.created_at),
              size: formatBytes(latest.size),
              total: data.backups.length,
            })
          : t("backup.none")}
      </p>
      <div className="border-t border-line/50 pt-3">
        <RestoreBackup backups={data.backups} />
      </div>
    </div>
  );
}

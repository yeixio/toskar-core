import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { api } from "@/lib/api";
import { formatDate } from "@/i18n/format";
import { ShownError, shownError } from "@/components/ui/ShownError";
import type { ChatImportPreview } from "@/types/api";
import { ImportSuggestions } from "./ImportSuggestions";

const SOURCES: Record<string, string> = {
  chatgpt: "ChatGPT",
  claude: "Claude",
  openwebui: "Open WebUI",
};

/**
 * Bring your history (#1359): an export from ChatGPT, Claude, or Open WebUI
 * is read on the Toskar computer, previewed, and the chats picked are saved
 * as the person's own, marked as imported. All of them can be removed in
 * one step.
 */
export function ChatImport() {
  const { t } = useTranslation("settings");
  const queryClient = useQueryClient();
  const [file, setFile] = useState<File | null>(null);
  const [preview, setPreview] = useState<ChatImportPreview | null>(null);
  const [picked, setPicked] = useState<Set<number>>(new Set());
  const [withProjects, setWithProjects] = useState(true);
  const [projectId, setProjectId] = useState("");
  const [done, setDone] = useState<string | null>(null);
  const [confirmRemove, setConfirmRemove] = useState(false);
  const projects = useQuery({
    queryKey: ["projects"],
    queryFn: () => api.listProjects(),
    retry: false,
  });
  const counts = useQuery({
    queryKey: ["chat-imports"],
    queryFn: () => api.getChatImports(),
    retry: false,
  });

  const read = useMutation({
    mutationFn: (f: File) => api.previewChatImport(f),
    onSuccess: (p) => {
      setPreview(p);
      setPicked(new Set(p?.chats.map((c) => c.index) ?? []));
    },
  });
  const save = useMutation({
    mutationFn: () =>
      api.importChats(
        file as File,
        [...picked],
        projectId || undefined,
        withProjects && (preview?.projects?.length ?? 0) > 0,
      ),
    onSuccess: (r) => {
      const made = r?.projects ?? 0;
      setDone(
        t("history.import.done", { count: r?.imported ?? 0 }) +
          (made > 0
            ? " " + t("history.import.madeProjects", { count: made })
            : ""),
      );
      if (made > 0)
        void queryClient.invalidateQueries({ queryKey: ["projects"] });
      setPreview(null);
      setFile(null);
      void queryClient.invalidateQueries({ queryKey: ["conversations"] });
      void queryClient.invalidateQueries({ queryKey: ["chat-imports"] });
    },
  });
  const remove = useMutation({
    mutationFn: () => api.removeImportedChats(),
    onSuccess: (r) => {
      setConfirmRemove(false);
      setDone(t("history.import.removed", { count: r?.removed ?? 0 }));
      void queryClient.invalidateQueries({ queryKey: ["conversations"] });
      void queryClient.invalidateQueries({ queryKey: ["chat-imports"] });
    },
  });
  const toggle = (i: number) =>
    setPicked((s) => {
      const next = new Set(s);
      if (next.has(i)) next.delete(i);
      else next.add(i);
      return next;
    });
  const imported = counts.data?.imported ?? 0;

  return (
    <div className="space-y-3 border-t border-line/50 pt-4">
      <div>
        <p className="text-sm font-medium text-ink">
          {t("history.import.title")}
        </p>
        <p className="mt-1 text-xs text-ink-muted">
          {t("history.import.hint")}
        </p>
      </div>
      <input
        type="file"
        accept=".zip,.json,application/zip,application/json"
        aria-label={t("history.import.choose")}
        className="block text-sm"
        onChange={(e) => {
          const f = e.target.files?.[0] ?? null;
          setFile(f);
          setPreview(null);
          setDone(null);
          if (f) read.mutate(f);
        }}
      />
      {read.isPending ? (
        <p className="text-xs text-ink-muted">{t("history.import.reading")}</p>
      ) : null}
      {read.error ? (
        <ShownError
          {...shownError(read.error)}
          className="text-xs text-danger"
        />
      ) : null}
      {preview ? (
        <div className="space-y-2">
          <p className="text-sm text-ink">
            {t("history.import.found", {
              count: preview.chats.length,
              source: SOURCES[preview.source] ?? preview.source,
              messages: preview.messages,
            })}
          </p>
          {preview.chats.length > 0 ? (
            <>
              <div className="flex gap-3 text-xs">
                <button
                  type="button"
                  className="text-primary hover:underline"
                  onClick={() =>
                    setPicked(new Set(preview.chats.map((c) => c.index)))
                  }
                >
                  {t("history.import.all")}
                </button>
                <button
                  type="button"
                  className="text-primary hover:underline"
                  onClick={() => setPicked(new Set())}
                >
                  {t("history.import.none")}
                </button>
              </div>
              <ul className="max-h-64 space-y-1 overflow-y-auto rounded-lg border border-line/50 p-2 text-sm">
                {preview.chats.map((c) => (
                  <li key={c.index}>
                    <label className="flex items-start gap-2">
                      <input
                        type="checkbox"
                        checked={picked.has(c.index)}
                        onChange={() => toggle(c.index)}
                      />
                      <span className="min-w-0">
                        <span className="block truncate text-ink">
                          {c.title}
                        </span>
                        <span className="block text-xs text-ink-muted">
                          {t("history.import.chatLine", {
                            date: formatDate(c.updated_at || c.created_at),
                            count: c.messages,
                          })}
                          {c.project ? ` · ${c.project}` : ""}
                        </span>
                      </span>
                    </label>
                  </li>
                ))}
              </ul>
              {preview.projects && preview.projects.length > 0 ? (
                <div className="space-y-1 text-sm">
                  <p className="text-ink">
                    {t("history.import.projectsFound", {
                      names: preview.projects.map((p) => p.name).join(", "),
                    })}
                  </p>
                  <label className="flex items-center gap-2 text-ink">
                    <input
                      type="checkbox"
                      checked={withProjects}
                      onChange={(e) => setWithProjects(e.target.checked)}
                    />
                    {t("history.import.makeProjects")}
                  </label>
                </div>
              ) : null}
              {(projects.data?.length ?? 0) > 0 ? (
                <label className="block text-sm text-ink">
                  {t("history.import.intoProject")}
                  <select
                    className="field mt-1 w-full"
                    value={projectId}
                    onChange={(e) => setProjectId(e.target.value)}
                  >
                    <option value="">{t("history.import.noProject")}</option>
                    {projects.data?.map((p) => (
                      <option key={p.id} value={p.id}>
                        {p.name}
                      </option>
                    ))}
                  </select>
                </label>
              ) : null}
              <button
                type="button"
                className="btn-primary"
                disabled={picked.size === 0 || save.isPending}
                onClick={() => save.mutate()}
              >
                {save.isPending
                  ? t("history.import.saving")
                  : t("history.import.import", { count: picked.size })}
              </button>
            </>
          ) : null}
        </div>
      ) : null}
      {save.error ? (
        <ShownError
          {...shownError(save.error)}
          className="text-xs text-danger"
        />
      ) : null}
      {done ? <p className="text-sm text-ink">{done}</p> : null}
      {imported > 0 ? (
        <div className="flex flex-wrap items-center gap-3 text-sm">
          <span className="text-ink-muted">
            {t("history.import.have", { count: imported })}
          </span>
          {confirmRemove ? (
            <>
              <button
                type="button"
                className="btn-danger"
                disabled={remove.isPending}
                onClick={() => remove.mutate()}
              >
                {t("history.import.removeConfirm", { count: imported })}
              </button>
              <button
                type="button"
                className="btn-secondary"
                onClick={() => setConfirmRemove(false)}
              >
                {t("history.import.cancel")}
              </button>
            </>
          ) : (
            <button
              type="button"
              className="btn-secondary"
              onClick={() => setConfirmRemove(true)}
            >
              {t("history.import.remove")}
            </button>
          )}
        </div>
      ) : null}
      {remove.error ? (
        <ShownError
          {...shownError(remove.error)}
          className="text-xs text-danger"
        />
      ) : null}
      {imported > 0 ? <ImportSuggestions /> : null}
    </div>
  );
}

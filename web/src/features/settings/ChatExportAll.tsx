import { useState } from "react";
import { useTranslation } from "react-i18next";
import { api } from "@/lib/api";
import { downloadText } from "@/lib/chatExport";
import { ShownError, shownError } from "@/components/ui/ShownError";

/** Export all of the person's chats as one JSON file (#1365). */
export function ChatExportAll() {
  const { t } = useTranslation("settings");
  const [busy, setBusy] = useState(false);
  const [done, setDone] = useState<number | null>(null);
  const [error, setError] = useState<unknown>(null);

  const run = async () => {
    setBusy(true);
    setDone(null);
    setError(null);
    try {
      const chats = (await api.getConversations()) ?? [];
      const out = [];
      for (const c of chats) {
        out.push({
          conversation: c,
          messages: (await api.getMessages(c.id)) ?? [],
        });
      }
      const day = new Date().toISOString().slice(0, 10);
      downloadText(
        `toskar-chats-${day}.json`,
        JSON.stringify(
          { exported_at: new Date().toISOString(), chats: out },
          null,
          2,
        ) + "\n",
        "application/json",
      );
      setDone(out.length);
    } catch (e) {
      setError(e);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="space-y-2 border-t border-line/50 pt-4">
      <div>
        <p className="text-sm font-medium text-ink">
          {t("history.exportAll.title")}
        </p>
        <p className="mt-1 text-xs text-ink-muted">
          {t("history.exportAll.hint")}
        </p>
      </div>
      <button
        type="button"
        className="btn-secondary"
        disabled={busy}
        onClick={() => void run()}
      >
        {busy ? t("history.exportAll.running") : t("history.exportAll.title")}
      </button>
      {done !== null ? (
        <p className="text-xs text-ink-muted">
          {t("history.exportAll.done", { total: done })}
        </p>
      ) : null}
      {error ? (
        <ShownError {...shownError(error)} className="text-xs text-danger" />
      ) : null}
    </div>
  );
}

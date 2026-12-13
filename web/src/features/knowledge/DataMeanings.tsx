import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { api } from "@/lib/api";
import type { DataMeaning, KnowledgeSource } from "@/types/api";
import { ShownError, shownError } from "@/components/ui/ShownError";

/** What words mean in a data source: Toskar saves these when someone
 * explains a column or a code in chat, and uses them in every answer after.
 * Here they can be read, corrected, added and forgotten (#1587). */
export function DataMeanings({ source }: { source: KnowledgeSource }) {
  const { t } = useTranslation("knowledge");
  const queryClient = useQueryClient();
  const key = ["knowledge", source.id, "meanings"];
  const meanings = useQuery({
    queryKey: key,
    queryFn: () => api.dataMeanings(source.id),
  });
  const changed = () => void queryClient.invalidateQueries({ queryKey: key });
  const [editing, setEditing] = useState<{
    id?: string;
    term: string;
    meaning: string;
  } | null>(null);
  const save = useMutation({
    mutationFn: (m: { term: string; meaning: string }) =>
      api.putDataMeaning(source.id, m),
    onSuccess: () => {
      setEditing(null);
      changed();
    },
  });
  const forget = useMutation({
    mutationFn: (m: DataMeaning) => api.deleteDataMeaning(source.id, m.id),
    onSuccess: changed,
  });
  const list = meanings.data ?? [];
  const form = editing && (
    <form
      className="space-y-2 rounded-lg bg-raised p-3"
      onSubmit={(e) => {
        e.preventDefault();
        if (editing.term.trim() && editing.meaning.trim())
          save.mutate({ term: editing.term, meaning: editing.meaning });
      }}
    >
      <label className="block space-y-1">
        <span className="text-xs text-ink">{t("words.term")}</span>
        <input
          className="field w-full"
          value={editing.term}
          readOnly={!!editing.id}
          maxLength={100}
          placeholder={t("words.termPlaceholder")}
          onChange={(e) => setEditing({ ...editing, term: e.target.value })}
        />
      </label>
      <label className="block space-y-1">
        <span className="text-xs text-ink">{t("words.meaning")}</span>
        <textarea
          className="field min-h-16 w-full"
          value={editing.meaning}
          maxLength={1000}
          placeholder={t("words.meaningPlaceholder")}
          onChange={(e) => setEditing({ ...editing, meaning: e.target.value })}
        />
      </label>
      <div className="flex gap-1.5">
        <button
          type="submit"
          className="btn-primary btn-sm"
          disabled={
            save.isPending || !editing.term.trim() || !editing.meaning.trim()
          }
        >
          {save.isPending ? t("row.saving") : t("row.save")}
        </button>
        <button
          type="button"
          className="btn-secondary btn-sm"
          onClick={() => setEditing(null)}
        >
          {t("row.cancel")}
        </button>
      </div>
    </form>
  );
  return (
    <section
      className="mt-3 space-y-2 border-t border-line pt-3"
      aria-label={t("words.title", { name: source.name })}
    >
      <p className="text-xs text-ink-muted">{t("words.hint")}</p>
      {meanings.isSuccess && list.length === 0 && !editing && (
        <p className="text-xs text-ink-faint">{t("words.none")}</p>
      )}
      <ul className="space-y-1.5">
        {list.map((m) =>
          editing?.id === m.id ? (
            <li key={m.id}>{form}</li>
          ) : (
            <li key={m.id} className="flex flex-wrap items-start gap-2 text-sm">
              <div className="min-w-0 flex-1">
                <span className="font-semibold text-ink">{m.term}</span>
                <span className="text-ink-muted">: {m.meaning}</span>
              </div>
              <div className="flex shrink-0 gap-1.5">
                <button
                  type="button"
                  className="btn-secondary btn-sm"
                  aria-label={t("words.editLabel", { term: m.term })}
                  onClick={() =>
                    setEditing({ id: m.id, term: m.term, meaning: m.meaning })
                  }
                >
                  {t("row.edit")}
                </button>
                <button
                  type="button"
                  className="btn-secondary btn-sm"
                  disabled={forget.isPending}
                  aria-label={t("words.forgetLabel", { term: m.term })}
                  onClick={() => forget.mutate(m)}
                >
                  {t("words.forget")}
                </button>
              </div>
            </li>
          ),
        )}
      </ul>
      {editing && !editing.id ? form : null}
      {!editing && (
        <button
          type="button"
          className="btn-secondary btn-sm"
          onClick={() => setEditing({ term: "", meaning: "" })}
        >
          {t("words.add")}
        </button>
      )}
      {(meanings.error || save.error || forget.error) && (
        <ShownError
          {...shownError(meanings.error ?? save.error ?? forget.error)}
          className="text-xs text-danger"
        />
      )}
    </section>
  );
}

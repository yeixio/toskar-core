import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { api } from "@/lib/api";
import { formatDateTime } from "@/i18n/format";
import { Toggle } from "@/components/ui/Toggle";
import { ShownError, shownError } from "@/components/ui/ShownError";
import type { Dependency } from "@/types/api";

/**
 * Settings › About › Dependencies (#1564): the programs Toskar installs for
 * features, each one's version and how it's kept up to date, Update now,
 * and the switch for automatic updates. Admins only.
 */
export function DependencyList({
  checked,
  disabled,
  onToggle,
}: {
  checked: boolean;
  disabled?: boolean;
  onToggle: () => void;
}) {
  const { t } = useTranslation("settings");
  const queryClient = useQueryClient();
  const query = useQuery({
    queryKey: ["dependencies"],
    queryFn: () => api.getDependencies(),
    // While one updates, look again until it's done.
    refetchInterval: (q) =>
      q.state.data?.dependencies.some((d) => d.state === "updating")
        ? 3000
        : false,
  });
  const update = useMutation({
    mutationFn: (id: string) => api.updateDependency(id),
    onSettled: () =>
      queryClient.invalidateQueries({ queryKey: ["dependencies"] }),
  });
  const keep = useMutation({
    mutationFn: ({
      id,
      updates,
    }: {
      id: string;
      updates: "automatic" | "off";
    }) => api.setDependencyUpdates(id, updates),
    onSettled: () =>
      queryClient.invalidateQueries({ queryKey: ["dependencies"] }),
  });
  const data = query.data;
  if (!data?.dependencies) return null;
  return (
    <div className="space-y-3 border-t border-line/50 pt-4">
      <div>
        <p className="text-sm font-medium text-ink">
          {t("about.dependencies.title")}
        </p>
        <p className="mt-1 text-xs text-ink-muted">
          {t("about.dependencies.hint")}
        </p>
      </div>
      <ul className="space-y-2">
        {data.dependencies.map((d) => (
          <DependencyRow
            key={d.id}
            dep={d}
            busy={update.isPending && update.variables === d.id}
            onUpdate={() => update.mutate(d.id)}
            // Each automatic one can keep its version (#1574), while
            // automatic updates are on for all.
            onKeep={
              checked &&
              !data.forced_off &&
              (d.updates === "automatic" || d.updates === "off")
                ? () =>
                    keep.mutate({
                      id: d.id,
                      updates: d.updates === "off" ? "automatic" : "off",
                    })
                : undefined
            }
          />
        ))}
      </ul>
      {update.error || keep.error ? (
        <ShownError
          {...shownError(update.error ?? keep.error)}
          className="text-xs text-danger"
        />
      ) : null}
      <div className="flex items-start justify-between gap-4">
        <div>
          <p className="text-sm font-medium text-ink">
            {t("about.dependencies.automatic")}
          </p>
          <p className="mt-1 text-xs text-ink-muted">
            {data.forced_off
              ? t("about.dependencies.forcedOff")
              : t("about.dependencies.automaticHint")}
          </p>
        </div>
        <Toggle
          label={t("about.dependencies.automatic")}
          checked={checked && !data.forced_off}
          disabled={disabled || data.forced_off}
          onChange={onToggle}
        />
      </div>
    </div>
  );
}

function DependencyRow({
  dep,
  busy,
  onUpdate,
  onKeep,
}: {
  dep: Dependency;
  busy: boolean;
  onUpdate: () => void;
  onKeep?: () => void;
}) {
  const { t } = useTranslation("settings");
  const how =
    dep.updates === "automatic"
      ? t("about.dependencies.updatesAutomatic")
      : dep.updates === "off"
        ? t("about.dependencies.updatesOff")
        : dep.updates === "bundled"
          ? t("about.dependencies.updatesBundled")
          : t("about.dependencies.updatesWithToskar");
  const details = [
    dep.installed
      ? dep.version
        ? t("about.dependencies.version", { version: dep.version })
        : null
      : t("about.dependencies.notInstalled"),
    how,
    dep.checked_at
      ? t("about.dependencies.checked", {
          when: formatDateTime(dep.checked_at),
        })
      : null,
    dep.updated_at
      ? t("about.dependencies.updated", {
          when: formatDateTime(dep.updated_at),
        })
      : null,
  ].filter(Boolean);
  return (
    <li className="flex items-start justify-between gap-4 text-sm">
      <div className="min-w-0">
        <p className="font-medium text-ink">{dep.name}</p>
        <p className="text-xs text-ink-muted">{details.join(" · ")}</p>
        {dep.state === "update_ready" &&
        dep.wanted &&
        dep.wanted !== dep.version ? (
          <p className="text-xs text-ink-muted">
            {t("about.dependencies.wanted", { version: dep.wanted })}
          </p>
        ) : null}
        {dep.state === "failed" && dep.problem ? (
          <p className="text-xs text-danger">
            {t("about.dependencies.failed", { problem: dep.problem })}
          </p>
        ) : null}
        {dep.state === "update_ready" && dep.problem ? (
          <p className="text-xs text-ink-muted">{dep.problem}</p>
        ) : null}
        {onKeep && dep.installed ? (
          <button
            type="button"
            className="mt-1 text-xs text-primary hover:underline"
            onClick={onKeep}
          >
            {dep.updates === "off"
              ? t("about.dependencies.updateAutomatically")
              : t("about.dependencies.keepVersion")}
          </button>
        ) : null}
      </div>
      {dep.state === "updating" || busy ? (
        <span className="shrink-0 text-xs text-ink-muted">
          {t("about.dependencies.updating")}
        </span>
      ) : dep.can_update ? (
        <button
          type="button"
          className="btn-secondary shrink-0 text-xs"
          onClick={onUpdate}
        >
          {t("about.dependencies.updateNow")}
        </button>
      ) : null}
    </li>
  );
}

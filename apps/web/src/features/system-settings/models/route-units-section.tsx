/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import React, { useState, useEffect, useRef, useMemo } from "react";
import { isAxiosError } from "axios";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

import {
  Table,
  TableHeader,
  TableBody,
  TableRow,
  TableHead,
  TableCell,
} from "@/components/ui/table";
import { Badge } from "@/components/ui/badge";
import { Switch } from "@/components/ui/switch";
import { Loader2, RefreshCw, GripVertical, Trash2 } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Checkbox } from "@/components/ui/checkbox";
import { Label } from "@/components/ui/label";

import { SettingsSection } from "../components/settings-section";
import { updateModelRouting } from "@/features/channels/api-model-routing";
import { NumericSpinnerInput } from "@/features/channels/components/numeric-spinner-input";
import {
  getRouteUnitAliases,
  getRouteUnits,
  updateRouteUnit,
  getDispatchPolicy,
  getContextRoutes,
  type RouteUnitAliasSummary,
  type RouteUnitView,
  type DispatchMode,
  type ContextRoute,
} from "./api-route-units";
import { formatLatency } from "@/features/performance-metrics/lib/format";

interface RouteUnitsSectionProps {
  // No defaultValues needed - data comes from API
}

interface ContextIntervalDraft {
  min: number;
  max: number;
  selectedUnitIds: number[];
  fallbackOrder: number[];
}

export function RouteUnitsSection({}: RouteUnitsSectionProps) {
  const { t } = useTranslation();
  const tRef = useRef(t);
  tRef.current = t;
  const [aliases, setAliases] = useState<RouteUnitAliasSummary[]>([]);
  const [policyAlias, setPolicyAlias] = useState<string>("");
  const [routeUnits, setRouteUnits] = useState<RouteUnitView[]>([]);
  const [loadingAliases, setLoadingAliases] = useState(true);
  const [loadingUnits, setLoadingUnits] = useState(false);
  const [savingIds, setSavingIds] = useState<Set<number>>(new Set());
  const [channelSearch, setChannelSearch] = useState("");
  const [selectedChannelIds, setSelectedChannelIds] = useState<Set<number>>(
    () => new Set(),
  );
  // Dispatch policy / context-range state
  const [dispatchMode, setDispatchMode] =
    useState<DispatchMode>("weighted_pool");
  const [contextRoutes, setContextRoutes] = useState<ContextRoute[]>([]);
  const [contextLoading, setContextLoading] = useState(false);
  const [drafts, setDrafts] = useState<ContextIntervalDraft[]>([]);
  const [reloadToken, setReloadToken] = useState(0);
  // Dispatch configuration is per alias; the flat view only filters channels.
  const policyUnits = useMemo(
    () => routeUnits.filter((unit) => unit.public_model_alias === policyAlias),
    [routeUnits, policyAlias],
  );
  const allUnitsById = useMemo(
    () => new Map(routeUnits.map((unit) => [unit.id, unit])),
    [routeUnits],
  );
  const unitById = useMemo(
    () => new Map(policyUnits.map((unit) => [unit.id, unit])),
    [policyUnits],
  );
  const unitByRoute = useMemo(() => {
    const map = new Map<string, RouteUnitView>();
    for (const unit of policyUnits) {
      map.set(`${unit.channel_id}:${unit.key_index}:${unit.upstream_model}`, unit);
    }
    return map;
  }, [policyUnits]);

  // Load aliases on mount
  useEffect(() => {
    const loadAliases = async () => {
      try {
        const data = await getRouteUnitAliases();
        setAliases(data);
        if (data.length > 0) {
          setPolicyAlias((prev) => (prev === "" ? data[0].alias : prev));
        }
      } catch (error) {
        toast.error(tRef.current("Failed to load route unit aliases"));
        console.error(error);
      } finally {
        setLoadingAliases(false);
      }
    };
    loadAliases();
  }, []);

  // Every alias contributes units to the channel-flat table. EWMA and share
  // figures move with traffic, so a reload is the only way to refresh them.
  useEffect(() => {
    if (aliases.length === 0) {
      setLoadingUnits(false);
      setRouteUnits([]);
      return;
    }

    let cancelled = false;
    const loadUnits = async () => {
      setLoadingUnits(true);
      try {
        const responses = await Promise.all(
          aliases.map((alias) => getRouteUnits(alias.alias)),
        );
        if (!cancelled) {
          const items = responses.flatMap((response) => response.items);
          setRouteUnits(items);
          // The debounce rollback rolls back to the last server-confirmed
          // value, so the confirmed set must refresh with every load.
          confirmedWeights.current = new Map(
            items.map((unit) => [unit.id, unit.static_weight]),
          );
        }
      } catch (error) {
        if (!cancelled) {
          toast.error(tRef.current("Failed to load route units"));
          console.error(error);
        }
      } finally {
        if (!cancelled) {
          setLoadingUnits(false);
        }
      }
    };
    loadUnits();
    return () => {
      cancelled = true;
    };
  }, [aliases, reloadToken]);

  // Load dispatch policy and context routes when the policy alias changes so
  // the strategy selector and interval editor reflect the saved configuration.
  useEffect(() => {
    if (!policyAlias) {
      setContextRoutes([]);
      setDrafts([]);
      setDispatchMode("weighted_pool");
      setContextLoading(false);
      return;
    }

    let cancelled = false;
    const loadPolicyAndRoutes = async () => {
      setContextLoading(true);
      try {
        const [policy, routesResp] = await Promise.all([
          getDispatchPolicy(policyAlias),
          getContextRoutes(policyAlias),
        ]);
        if (cancelled) return;
        setDispatchMode((policy.mode as DispatchMode) || "weighted_pool");
        setContextRoutes(routesResp?.items ?? []);
      } catch (error) {
        if (!cancelled) {
          const status = isAxiosError(error) ? error.response?.status : undefined;
          if (status === 404) {
            toast.error(
              tRef.current("Backend not updated: dispatch policy endpoint unavailable"),
            );
            setDispatchMode("weighted_pool");
            setContextRoutes([]);
            setDrafts([]);
          } else {
            toast.error(tRef.current("Failed to load dispatch policy"));
          }
          console.error(error);
        }
      } finally {
        if (!cancelled) {
          setContextLoading(false);
        }
      }
    };
    loadPolicyAndRoutes();
    return () => {
      cancelled = true;
    };
  }, [policyAlias]);

  // Reconstruct interval drafts whenever context routes or route units change.
  const draftSeedRef = useRef("");
  useEffect(() => {
    const seed = `${contextRoutes
      .map((r) => `${r.id}:${r.context_min}:${r.context_max}:${r.sort_order}`)
      .join("|")}::${policyUnits.map((u) => u.id).join(",")}`;
    if (draftSeedRef.current === seed) return;
    draftSeedRef.current = seed;
    const groups = new Map<
      string,
      {
        min: number;
        max: number;
        ids: Set<number>;
        routes: ContextRoute[];
      }
    >();
    for (const r of contextRoutes) {
      const key = `${r.context_min}:${r.context_max}`;
      if (!groups.has(key)) {
        groups.set(key, {
          min: r.context_min,
          max: r.context_max,
          ids: new Set<number>(),
          routes: [],
        });
      }
      const g = groups.get(key)!;
      const unit = unitByRoute.get(
        `${r.channel_id}:${r.key_index}:${r.upstream_model}`,
      );
      if (unit) g.ids.add(unit.id);
      g.routes.push(r);
    }
    const nextDrafts: ContextIntervalDraft[] = Array.from(groups.values()).map(
      (g) => {
        const orderedIds = g.routes
          .slice()
          .sort((a, b) => a.sort_order - b.sort_order)
          .map(
            (r) =>
              unitByRoute.get(
                `${r.channel_id}:${r.key_index}:${r.upstream_model}`,
              )?.id,
          )
          .filter((id): id is number => id !== undefined);
        // Only enabled route units remain in the fallback order.
        const enabledOrdered = orderedIds.filter(
          (id) => unitById.get(id)?.enabled,
        );
        const selectedEnabled = Array.from(g.ids).filter(
          (id) => unitById.get(id)?.enabled,
        );
        const fallbackOrder = [...new Set(enabledOrdered)];
        for (const id of selectedEnabled) {
          if (!fallbackOrder.includes(id)) fallbackOrder.push(id);
        }
        return {
          min: g.min,
          max: g.max,
          selectedUnitIds: Array.from(g.ids),
          fallbackOrder,
        };
      },
    );
    setDrafts(nextDrafts);
  }, [contextRoutes, policyUnits, unitById, unitByRoute]);

  // Chips list every channel with routes, even while a search or selection is
  // active, so the operator can always switch the filter.
  const channelOptions = useMemo(() => {
    const byId = new Map<number, { channelId: number; name: string }>();
    for (const unit of routeUnits) {
      if (!byId.has(unit.channel_id)) {
        byId.set(unit.channel_id, {
          channelId: unit.channel_id,
          name: unit.channel_name,
        });
      }
    }
    return Array.from(byId.values()).sort(
      (a, b) => a.channelId - b.channelId,
    );
  }, [routeUnits]);

  // One card per channel; within it the routes keep the original table. Search
  // and the channel chips filter cards, not individual rows.
  const aliasGroups = useMemo(() => {
    const byAlias = new Map<
      string,
      {
        alias: string;
        units: RouteUnitView[];
      }
    >();
    for (const unit of routeUnits) {
      let group = byAlias.get(unit.public_model_alias);
      if (!group) {
        group = { alias: unit.public_model_alias, units: [] };
        byAlias.set(unit.public_model_alias, group);
      }
      group.units.push(unit);
    }

    const query = channelSearch.trim().toLowerCase();
    // Channel chips still filter: only units of the selected channels remain,
    // then the remaining units are grouped by their public model alias.
    const selected = selectedChannelIds;
    return Array.from(byAlias.values())
      .map((group) => ({
        ...group,
        units: group.units.filter((unit) => {
          if (selected.size > 0 && !selected.has(unit.channel_id)) return false;
          if (!query) return true;
          return (
            unit.channel_name.toLowerCase().includes(query) ||
            String(unit.channel_id).includes(query) ||
            unit.upstream_model.toLowerCase().includes(query) ||
            group.alias.toLowerCase().includes(query)
          );
        }),
      }))
      .filter((group) => group.units.length > 0)
      .sort((a, b) => a.alias.localeCompare(b.alias));
  }, [routeUnits, channelSearch, selectedChannelIds]);

  // Totals are derived from the rows on screen so the badges cannot disagree
  // with the table. A route weighing 10x+ below its channel's strongest peer is
  // almost always a stray edit: it keeps serving but its share collapses.
  const summarizeUnits = (units: RouteUnitView[]) => {
    const enabled: RouteUnitView[] = [];
    const lopsided = new Set<number>();
    let totalWeight = 0;
    let degraded = 0;
    let unsampled = 0;
    let poolMaxWeight = 0;
    for (const unit of units) {
      if (unit.sample_count === 0) unsampled++;
      if (!unit.enabled) continue;
      enabled.push(unit);
      totalWeight += unit.static_weight;
      if (unit.health_multiplier < 1) degraded++;
      if (unit.static_weight > poolMaxWeight) poolMaxWeight = unit.static_weight;
    }
    if (poolMaxWeight > 0) {
      for (const unit of enabled) {
        if (unit.static_weight * 10 <= poolMaxWeight) lopsided.add(unit.id);
      }
    }
    return {
      total: units.length,
      enabled: enabled.length,
      totalWeight,
      degraded,
      unsampled,
      lopsided,
    };
  };

  const toggleChannel = (channelId: number) => {
    setSelectedChannelIds((prev) => {
      const next = new Set(prev);
      if (next.has(channelId)) next.delete(channelId);
      else next.add(channelId);
      return next;
    });
  };
  const debounceTimers = useRef<Map<number, NodeJS.Timeout>>(new Map());
  const pendingWeights = useRef<Map<number, number>>(new Map());
  // Last server-confirmed weight per unit: the rollback baseline for the
  // debounced weight save. allUnitsById already reflects optimistic edits, so
  // it cannot tell a failed PUT what the server last accepted.
  const confirmedWeights = useRef<Map<number, number>>(new Map());

  const handlePriorityChange = async (unit: RouteUnitView, newPriority: number) => {
    const original = unit.model_priority;
    setRouteUnits((prev) =>
      prev.map((u) =>
        u.id === unit.id
          ? { ...u, model_priority: newPriority, priority_override: true }
          : u,
      ),
    );
    setSavingIds((prev) => new Set(prev).add(unit.id));
    try {
      await updateModelRouting({
        channel_id: unit.channel_id,
        model: unit.public_model_alias,
        priority: newPriority,
      });
      toast.success(t("Priority updated successfully"));
    } catch (error) {
      setRouteUnits((prev) =>
        prev.map((u) =>
          u.id === unit.id
            ? { ...u, model_priority: original, priority_override: unit.priority_override }
            : u,
        ),
      );
      toast.error(t("Failed to update priority"));
      console.error(error);
    } finally {
      setSavingIds((prev) => {
        const next = new Set(prev);
        next.delete(unit.id);
        return next;
      });
    }
  };

  const handleWeightChange = async (id: number, newWeight: number) => {
    // Capture original weight for potential rollback
    const unit = allUnitsById.get(id);
    if (!unit) return;
    const originalWeight = unit.static_weight;

    // Debounce: only send PUT after 500ms of no further changes for this id
    const existingTimer = debounceTimers.current.get(id);
    if (existingTimer) {
      clearTimeout(existingTimer);
    }

    // Optimistic update immediately
    setRouteUnits((prev) =>
      prev.map((u) => (u.id === id ? { ...u, static_weight: newWeight } : u)),
    );

    pendingWeights.current.set(id, newWeight);
    const timer = setTimeout(async () => {
      debounceTimers.current.delete(id);
      pendingWeights.current.delete(id);
      setSavingIds((prev) => new Set(prev).add(id));
      try {
        await updateRouteUnit(id, { static_weight: newWeight });
        confirmedWeights.current.set(id, newWeight);
        toast.success(t("Weight updated successfully"));
      } catch (error) {
        // Roll back only when no newer edit is pending for this unit; a newer
        // pending edit owns the row until its own PUT resolves.
        if (!pendingWeights.current.has(id)) {
          const confirmed = confirmedWeights.current.get(id) ?? originalWeight;
          setRouteUnits((prev) =>
            prev.map((u) => (u.id === id ? { ...u, static_weight: confirmed } : u)),
          );
        }
        toast.error(t("Failed to update weight"));
        console.error(error);
      } finally {
        setSavingIds((prev) => {
          const next = new Set(prev);
          next.delete(id);
          return next;
        });
      }
    }, 500);

    debounceTimers.current.set(id, timer);
  };

  const handleEnabledChange = async (id: number, newEnabled: boolean) => {
    // Capture original for rollback before the optimistic update lands.
    const unit = allUnitsById.get(id);
    const originalEnabled = unit?.enabled ?? !newEnabled;
    // Optimistic update
    setRouteUnits((prev) =>
      prev.map((u) => (u.id === id ? { ...u, enabled: newEnabled } : u)),
    );

    // Mark as saving
    setSavingIds((prev) => new Set(prev).add(id));

    try {
      await updateRouteUnit(id, { enabled: newEnabled });
      toast.success(t("Status updated successfully"));
    } catch (error) {
      // Rollback only the affected row using the captured original value.
      setRouteUnits((prev) =>
        prev.map((u) => (u.id === id ? { ...u, enabled: originalEnabled } : u)),
      );
      toast.error(t("Failed to update status"));
      console.error(error);
    } finally {
      setSavingIds((prev) => {
        const next = new Set(prev);
        next.delete(id);
        return next;
      });
    }
  };

  // A weight committed inside the debounce window must still reach the server
  // when the page is left; the timer itself is cancelled on unmount.
  useEffect(() => {
    const timers = debounceTimers.current;
    const pending = pendingWeights.current;
    return () => {
      timers.forEach((timer, id) => {
        clearTimeout(timer);
        const weight = pending.get(id);
        if (weight !== undefined) {
          void updateRouteUnit(id, { static_weight: weight }).catch(console.error);
        }
      });
      timers.clear();
      pending.clear();
    };
  }, []);


  const addInterval = () => {
    setDrafts((prev) => [
      ...prev,
      { min: 0, max: 0, selectedUnitIds: [], fallbackOrder: [] },
    ]);
  };

  const removeInterval = (index: number) => {
    setDrafts((prev) => prev.filter((_, i) => i !== index));
  };

  const updateDraft = (index: number, patch: Partial<ContextIntervalDraft>) => {
    setDrafts((prev) =>
      prev.map((d, i) => (i === index ? { ...d, ...patch } : d)),
    );
  };

  const toggleUnit = (index: number, unitId: number) => {
    const unit = unitById.get(unitId);
    if (!unit?.enabled) return;
    setDrafts((prev) =>
      prev.map((d, i) => {
        if (i !== index) return d;
        const selected = d.selectedUnitIds.includes(unitId);
        if (selected) {
          return {
            ...d,
            selectedUnitIds: d.selectedUnitIds.filter((id) => id !== unitId),
            fallbackOrder: d.fallbackOrder.filter((id) => id !== unitId),
          };
        }
        return {
          ...d,
          selectedUnitIds: [...d.selectedUnitIds, unitId],
          fallbackOrder: d.fallbackOrder.includes(unitId)
            ? d.fallbackOrder
            : [...d.fallbackOrder, unitId],
        };
      }),
    );
  };

  // Single list per interval: checked units first in fallback order (ranked),
  // then channel-enabled units not yet included (rank "—", draggable into
  // place). Channel-disabled units are filtered out entirely.
  const orderedFallbackUnits = (draft: ContextIntervalDraft) => {
    const ordered: { unit: RouteUnitView; rank: number }[] = [];
    for (const id of draft.fallbackOrder) {
      const unit = unitById.get(id);
      if (unit?.enabled) ordered.push({ unit, rank: ordered.length + 1 });
    }
    const included = new Set(draft.fallbackOrder);
    const unordered = policyUnits
      .filter((unit) => unit.enabled && !included.has(unit.id))
      .map((unit) => ({ unit, rank: 0 }));
    return [...ordered, ...unordered];
  };

  const handleFallbackDragStart =
    (interval: number, unitId: number) =>
    (e: React.DragEvent<HTMLDivElement>) => {
      e.dataTransfer.setData("text/plain", `${interval}:${unitId}`);
      e.dataTransfer.effectAllowed = "move";
    };

  const handleFallbackDragOver = (e: React.DragEvent<HTMLDivElement>) => {
    e.preventDefault();
    e.dataTransfer.dropEffect = "move";
  };

  const handleFallbackDrop =
    (interval: number, targetUnitId: number) =>
    (e: React.DragEvent<HTMLDivElement>) => {
      e.preventDefault();
      const raw = e.dataTransfer.getData("text/plain");
      const [dragInterval, draggedRaw] = raw.split(":");
      if (Number(dragInterval) !== interval) return;
      const draggedId = Number(draggedRaw);
      if (!Number.isFinite(draggedId) || draggedId === targetUnitId) return;
      setDrafts((prev) =>
        prev.map((d, i) => {
          if (i !== interval) return d;
          const order = [...d.fallbackOrder];
          const fromIdx = order.indexOf(draggedId);
          const toIdx = order.indexOf(targetUnitId);
          // Reordering only: both endpoints must already be included. Dropping
          // onto an unchecked row is a no-op — inclusion happens via checkbox.
          if (fromIdx < 0 || toIdx < 0 || fromIdx === toIdx) return d;
          order.splice(fromIdx, 1);
          order.splice(toIdx, 0, draggedId);
          return {
            ...d,
            fallbackOrder: order,
            selectedUnitIds: order.filter(
              (id) => unitById.get(id)?.enabled,
            ),
          };
        }),
      );
    };

  const tableHeader = useMemo(
    () => (
      <TableHeader>
        <TableRow>
          <TableHead className="w-[32px]">
            <span className="sr-only">{t("Status")}</span>
          </TableHead>
          <TableHead>{t("Scheduling Model")}</TableHead>
          <TableHead className="w-[100px]" title={t(
            "Model priority overrides the channel default; higher priorities are tried first.",
          )}>
            {t("Priority")}
          </TableHead>
          <TableHead className="w-[110px]" title={t(
            "Weight splits traffic among channels of the same priority; higher priorities are tried first.",
          )}>
            {t("Weight")}
          </TableHead>
          <TableHead className="w-[90px]">{t("Enabled")}</TableHead>
          <TableHead className="w-[130px]">
            {t("Expected")}
          </TableHead>
          <TableHead className="w-[110px]">{t("Status")}</TableHead>
          <TableHead className="w-[150px]">
            {t("Traffic")}
          </TableHead>
          <TableHead className="w-[130px]">{t("Score")}</TableHead>
        </TableRow>
      </TableHeader>
    ),
    [t],
  );

  const isSaving = (id: number) => savingIds.has(id);

  // The health multiplier comes from the unit health state machine: 1.0 for a
  // settled route, the EWMA score times its slow-start ramp while recovering,
  // and 0 while cooling or terminally disabled. Naming the state is what
  // makes a low final score explainable.
  const healthLabel = (multiplier: number) => {
    if (multiplier <= 0) return t("Isolated");
    if (multiplier < 1) return t("Degraded");
    return t("Healthy");
  };

  const healthClass = (multiplier: number) => {
    if (multiplier <= 0) return "text-red-600 dark:text-red-400";
    if (multiplier < 1) return "text-amber-600 dark:text-amber-400";
    return "text-green-600 dark:text-green-400";
  };

  // Leading status dot: gray = disabled, red = unavailable (cooling or
  // isolated), amber = degraded, green = healthy.
  const statusDotClass = (unit: RouteUnitView) => {
    if (!unit.enabled || unit.channel_status !== 1) return "bg-muted-foreground/50";
    if (unit.health_multiplier <= 0) return "bg-red-500";
    if (unit.health_multiplier < 1) return "bg-amber-500";
    return "bg-emerald-500";
  };

  const statusDotTitle = (unit: RouteUnitView) => {
    if (!unit.enabled || unit.channel_status !== 1) return t("Disabled");
    return healthLabel(unit.health_multiplier);
  };

  const renderUnitRow = (
    unit: RouteUnitView,
    _index: number,
    lopsided: boolean,
    channelWeightTotal: number,
  ) => (
    <TableRow key={unit.id} className={unit.enabled ? undefined : "opacity-60"}>
      <TableCell>
        <span
          className={`inline-block size-2 rounded-full ${statusDotClass(unit)}`}
          title={statusDotTitle(unit)}
        />
      </TableCell>
      <TableCell>
        <div className="flex flex-col gap-0.5">
          <div className="flex flex-wrap items-center gap-1.5">
            <span className="text-sm font-medium">{unit.public_model_alias}</span>
            {unit.key_index > 0 && (
              <Badge variant="secondary" className="font-mono text-[10px]">
                {t("key")} {unit.key_index}
              </Badge>
            )}
          </div>
          <div className="flex items-center gap-1">
            <span className="text-muted-foreground truncate font-mono text-[10px]">
              #{unit.channel_id} {unit.channel_name}
            </span>
            <Badge variant="outline" className="font-mono text-[10px]">
              p {unit.channel_priority}
            </Badge>
            <Badge variant="outline" className="font-mono text-[10px]">
              w {unit.channel_weight}
            </Badge>
          </div>
        </div>
      </TableCell>

      <TableCell>
        <div className="flex items-center gap-1">
          <NumericSpinnerInput
            value={unit.model_priority}
            onChange={(value) => void handlePriorityChange(unit, value)}
            min={0}
            step={1}
            disabled={loadingUnits || isSaving(unit.id)}
            className="w-[90px]"
          />
          {unit.priority_override && (
            <span className="text-[10px] text-amber-600" title={t("Model priority overrides channel default")}>★</span>
          )}
        </div>
      </TableCell>

      <TableCell>
        <div className="flex items-center gap-1.5">
          <NumericSpinnerInput
            value={unit.static_weight}
            onChange={(value) => handleWeightChange(unit.id, value)}
            min={0}
            step={1}
            disabled={loadingUnits || isSaving(unit.id)}
            className="w-[90px]"
          />
          {lopsided && (
            <span
              className="text-amber-600 dark:text-amber-400"
              title={t(
                "Weight is far below this alias pool maximum, so its traffic share is near zero.",
              )}
            >
              ⚠
            </span>
          )}
        </div>
      </TableCell>

      <TableCell>
        <Switch
          checked={unit.enabled}
          onCheckedChange={(checked) => handleEnabledChange(unit.id, checked)}
          disabled={loadingUnits || isSaving(unit.id)}
          aria-label={t(
            unit.enabled ? "Disable route unit" : "Enable route unit",
          )}
        />
      </TableCell>

      <TableCell className="font-mono text-sm">
        <div className="flex flex-col gap-0.5">
          <span>
            {channelWeightTotal > 0
              ? `${(((unit.enabled ? unit.static_weight : 0) / channelWeightTotal) * 100).toFixed(1)}%`
              : "0.0%"}
          </span>
          <span className="text-xs text-muted-foreground">
            {unit.share_opportunities > 0
              ? `${(unit.actual_share * 100).toFixed(1)}% · ${unit.share_selections}/${unit.share_opportunities}`
              : t("no traffic yet")}
          </span>
        </div>
      </TableCell>


      <TableCell className="text-sm">
        <div className="flex flex-col gap-0.5">
          <span className={healthClass(unit.health_multiplier)}>
            {healthLabel(unit.health_multiplier)}
          </span>
          <span className="font-mono text-xs text-muted-foreground">
            ×{unit.health_multiplier.toFixed(2)}
          </span>
        </div>
      </TableCell>

      {/* TTFT follows its own scale (seconds once it reaches one second). */}
      <TableCell className="font-mono text-xs text-muted-foreground">
        {unit.sample_count > 0 ? (
          <div className="flex flex-col gap-0.5">
            <span>
              {formatLatency(unit.ttft_ewma_ms)} {t("TTFT")}
            </span>
            <span>
              {unit.tps_ewma.toFixed(1)} {t("tok/s")}
            </span>
          </div>
        ) : (
          "—"
        )}
      </TableCell>

      <TableCell className="font-mono text-sm">
        <div className="flex flex-col gap-0.5">
          <span>
            {(
              (unit.static_weight + 1) *
              unit.ewma_quality *
              unit.health_multiplier *
              unit.share_correction
            ).toFixed(2)}
          </span>
        </div>
      </TableCell>
    </TableRow>
  );

  if (loadingAliases) {
    return (
      <SettingsSection title={t("Route Units")}>
        <div className="flex items-center justify-center py-12">
          <Loader2 className="h-6 w-6 animate-spin text-muted-foreground" />
          <span className="ml-2 text-muted-foreground">
            {t("Loading aliases...")}
          </span>
        </div>
      </SettingsSection>
    );
  }

  if (aliases.length === 0) {
    return (
      <SettingsSection title={t("Route Units")}>
        <div className="text-center py-12 text-muted-foreground">
          {t("No route unit aliases found")}
        </div>
      </SettingsSection>
    );
  }

  return (
    <SettingsSection title={t("Route Units")}>
      <div className="space-y-6">
        {/* Channel filter: text search plus multi-select channel buttons. */}
        <div className="space-y-3">
          <div className="flex flex-wrap items-center gap-2">
            <Input
              value={channelSearch}
              onChange={(event) => setChannelSearch(event.target.value)}
              placeholder={t("Filter channels")}
              aria-label={t("Filter channels")}
              className="min-w-[220px] flex-1"
            />
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => setReloadToken((token) => token + 1)}
              disabled={loadingUnits}
            >
              <RefreshCw
                className={loadingUnits ? "h-4 w-4 animate-spin" : "h-4 w-4"}
              />
              {t("Refresh")}
            </Button>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <span className="text-muted-foreground shrink-0 text-xs">
              {t("Channels")}
            </span>
            <Button
              type="button"
              size="sm"
              variant={selectedChannelIds.size === 0 ? "default" : "outline"}
              aria-pressed={selectedChannelIds.size === 0}
              onClick={() => setSelectedChannelIds(new Set())}
            >
              {t("All")}
            </Button>
            {channelOptions.map((option) => {
              const active = selectedChannelIds.has(option.channelId);
              return (
                <Button
                  key={option.channelId}
                  type="button"
                  size="sm"
                  variant={active ? "default" : "outline"}
                  aria-pressed={active}
                  onClick={() => toggleChannel(option.channelId)}
                >
                  {option.name}
                  <span className="text-muted-foreground ml-1 font-mono text-[10px]">
                    #{option.channelId}
                  </span>
                </Button>
              );
            })}
          </div>
        </div>

        {/* Flat by channel: one card per channel, its routes in the original
            table. Search and chips select which cards are visible. */}
        {loadingUnits ? (
          <div className="flex items-center justify-center gap-2 py-8">
            <Loader2 className="h-5 w-5 animate-spin text-muted-foreground" />
            <span className="text-muted-foreground">
              {t("Loading route units...")}
            </span>
          </div>
        ) : aliasGroups.length === 0 ? (
          <div className="py-8 text-center text-muted-foreground">
            {routeUnits.length === 0
              ? t("No route units for this alias")
              : t("No matching results")}
          </div>
        ) : (
          <div className="space-y-4">
            {aliasGroups.map((group) => {
              const summary = summarizeUnits(group.units);
              return (
                <section
                  key={group.alias}
                  className="space-y-3 rounded-lg border bg-background/40 p-3 [content-visibility:auto] [contain-intrinsic-size:0_240px]"
                >
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="font-medium">{group.alias}</span>
                    <Badge variant="outline">
                      {t("Routes")}: {summary.enabled}/{summary.total}
                    </Badge>
                    <Badge variant="outline">
                      {t("Total weight")}: {summary.totalWeight}
                    </Badge>
                    {summary.degraded > 0 && (
                      <Badge
                        variant="outline"
                        className="text-amber-600 dark:text-amber-400"
                      >
                        {t("Degraded")}: {summary.degraded}
                      </Badge>
                    )}
                    {summary.unsampled > 0 && (
                      <Badge
                        variant="outline"
                        className="text-muted-foreground"
                      >
                        {t("Awaiting samples")}: {summary.unsampled}
                      </Badge>
                    )}
                    {summary.lopsided.size > 0 && (
                      <Badge
                        variant="outline"
                        className="text-amber-600 dark:text-amber-400"
                      >
                        {t("Lopsided weights")}: {summary.lopsided.size}
                      </Badge>
                    )}
                  </div>
                  <div className="overflow-x-auto">
                    <Table>
                      {tableHeader}
                      <TableBody>
                        {group.units.map((unit, index) =>
                          renderUnitRow(
                            unit,
                            index,
                            summary.lopsided.has(unit.id),
                            summary.totalWeight,
                          ),
                        )}
                      </TableBody>
                    </Table>
                  </div>
                </section>
              );
            })}
          </div>
        )}

        {dispatchMode === "context_range" && (
              <div className="space-y-4">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    onClick={addInterval}
                  >
                    {t("Add interval")}
                  </Button>
                  <p className="text-muted-foreground text-xs">
                    {t("Unit: tokens; max 0 means unbounded")}
                  </p>
                </div>

                {contextLoading && (
                  <div className="flex items-center justify-center py-8">
                    <Loader2 className="h-5 w-5 animate-spin text-muted-foreground" />
                  </div>
                )}

                {!contextLoading && drafts.length === 0 && (
                  <div className="text-center py-8 text-muted-foreground">
                    {t("No context intervals configured")}
                  </div>
                )}

                {drafts.map((draft, index) => {
                  const fallbackUnits = orderedFallbackUnits(draft);
                  return (
                  <div key={index} className="space-y-4 rounded-lg border p-4">
                    <div className="flex items-center gap-2">
                      <span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-full bg-muted font-mono text-xs font-medium">
                        {index + 1}
                      </span>
                      <div className="flex min-w-0 flex-1 flex-col gap-1.5">
                        <Input
                          type="number"
                          min={0}
                          value={draft.min === 0 ? "" : draft.min}
                          placeholder={t("Min tokens")}
                          onChange={(e) =>
                            updateDraft(index, {
                              min: Number(e.target.value) || 0,
                            })
                          }
                          className="h-8 w-full [appearance:textfield] [&::-webkit-inner-spin-button]:appearance-none [&::-webkit-outer-spin-button]:appearance-none"
                          aria-label={t("Min tokens")}
                        />
                        <Input
                          type="number"
                          min={0}
                          value={draft.max === 0 ? "" : draft.max}
                          placeholder={t("Max tokens")}
                          onChange={(e) =>
                            updateDraft(index, {
                              max: Number(e.target.value) || 0,
                            })
                          }
                          className="h-8 w-full [appearance:textfield] [&::-webkit-inner-spin-button]:appearance-none [&::-webkit-outer-spin-button]:appearance-none"
                          aria-label={t("Max tokens (0 = unbounded)")}
                        />
                      </div>
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon-sm"
                        onClick={() => removeInterval(index)}
                        aria-label={t("Remove interval")}
                      >
                        <Trash2 className="h-4 w-4 text-muted-foreground" />
                      </Button>
                    </div>

                    <div className="space-y-1.5">
                      <Label>{t("Included route units")}</Label>
                      <p className="text-xs text-muted-foreground">
                        {t(
                          "Drag to set the fallback order. Disabled units are excluded.",
                        )}
                      </p>
                      {fallbackUnits.length === 0 ? (
                        <div className="text-sm text-muted-foreground">
                          {t("No route units for this alias")}
                        </div>
                      ) : (
                        <div className="space-y-1">
                          {fallbackUnits.map(({ unit, rank }) => (
                            <div
                              key={unit.id}
                              draggable
                              onDragStart={handleFallbackDragStart(
                                index,
                                unit.id,
                              )}
                              onDragOver={handleFallbackDragOver}
                              onDrop={handleFallbackDrop(index, unit.id)}
                              className="flex select-none cursor-move items-center gap-2 rounded-md border bg-background px-2 py-2 text-sm transition-colors hover:border-primary/40 hover:bg-muted/40"
                            >
                              <GripVertical className="h-4 w-4 shrink-0 text-muted-foreground" />
                              {rank > 0 && (
                                <span className="w-5 shrink-0 text-center font-mono text-xs tabular-nums text-muted-foreground">
                                  {rank}
                                </span>
                              )}
                              <span className="min-w-0 flex-1 truncate">
                                {unit.channel_name} · {unit.upstream_model}
                              </span>
                              <Checkbox
                                checked={draft.selectedUnitIds.includes(
                                  unit.id,
                                )}
                                onCheckedChange={() =>
                                  toggleUnit(index, unit.id)
                                }
                                aria-label={t("Included route units")}
                              />
                            </div>
                          ))}
                        </div>
                      )}
                    </div>
                  </div>
                  );
                })}
              </div>
            )}

            {dispatchMode === "delegate" && (
              <p className="text-sm text-muted-foreground">
                {t(
                  "Delegate mode forwards routing to the configured fallback alias.",
                )}
              </p>
            )}
      </div>
    </SettingsSection>
  );
}

"use client";

import { motion, useReducedMotion } from "motion/react";
import { useState } from "react";

import { NumberTicker } from "@/components/ui/number-ticker";
import { useI18n } from "@/i18n";
import type { OverviewData } from "@/types/domain";
import { severityLabelKeys } from "@/utils/labels";

const severityColors: Record<string, string> = {
  CRITICAL: "var(--critical)",
  HIGH: "var(--high)",
  MEDIUM: "var(--medium)",
  LOW: "var(--low)",
};

export function SeverityChart({ data }: { data: OverviewData["severity"] }) {
  const { locale, t } = useI18n();
  const reduced = useReducedMotion();
  const [selected, setSelected] = useState<string | null>(null);
  const total = data.reduce((sum, item) => sum + item.count, 0);
  const active = data.find((item) => item.name === selected);
  const format = new Intl.NumberFormat(locale);
  const percent = new Intl.NumberFormat(locale, { style: "percent", maximumFractionDigits: 1 });

  return (
    <section className="panel severity-panel" aria-labelledby="severity-chart-title">
      <h3 id="severity-chart-title">{t("overview.severityDistribution")}</h3>
      {total > 0 ? (
        <div className="severity-chart">
          <div className="severity-donut">
            <svg viewBox="0 0 120 120" aria-hidden="true">
              <circle className="severity-track" cx="60" cy="60" r="48" strokeWidth="12" fill="none" />
              {data.map((item, index) => {
                const share = (item.count / total) * 100;
                // ponytail: four fixed groups; use prefix sums if categories become unbounded.
                const start = (data.slice(0, index).reduce((sum, previous) => sum + previous.count, 0) / total) * 100;
                const length = share - (share === 100 ? 0 : Math.min(1.2, share / 3));
                const dash = `${length} ${100 - length}`;
                return (
                  <motion.circle
                    key={item.name}
                    data-severity={item.name}
                    cx="60"
                    cy="60"
                    r="48"
                    pathLength="100"
                    fill="none"
                    stroke={severityColors[item.name] ?? "var(--ink-soft)"}
                    strokeWidth="12"
                    strokeDashoffset={-start}
                    transform="rotate(-90 60 60)"
                    initial={{ strokeDasharray: reduced ? dash : "0 100" }}
                    whileInView={{ strokeDasharray: dash }}
                    animate={{
                      opacity: active && active.name !== item.name ? 0.22 : 1,
                      strokeWidth: active?.name === item.name ? 14 : 12,
                    }}
                    viewport={{ once: true }}
                    transition={{
                      duration: reduced ? 0 : 0.7,
                      delay: reduced ? 0 : index * 0.06,
                      opacity: { duration: reduced ? 0 : 0.15, delay: 0 },
                      strokeWidth: { duration: reduced ? 0 : 0.15, delay: 0 },
                    }}
                  />
                );
              })}
            </svg>
            <div className="severity-center" aria-live="polite" aria-atomic="true">
              <strong>
                <NumberTicker value={active?.count ?? total} locale={locale} />
              </strong>
              <span>{active ? t(severityLabelKeys[active.name] ?? active.name) : t("overview.classifiedCves")}</span>
            </div>
          </div>
          <ul className="severity-legend">
            {data.map((item) => (
              <li key={item.name}>
                <button
                  type="button"
                  className="severity-legend-item"
                  aria-pressed={active?.name === item.name}
                  onClick={() => setSelected(active?.name === item.name ? null : item.name)}
                >
                  <span
                    className="severity-swatch"
                    style={{ background: severityColors[item.name] }}
                    aria-hidden="true"
                  />
                  <span>{t(severityLabelKeys[item.name] ?? item.name)}</span>
                  <strong>{format.format(item.count)}</strong>
                  <span className="chart-share">{percent.format(item.count / total)}</span>
                </button>
              </li>
            ))}
          </ul>
        </div>
      ) : (
        <div className="empty-state">{t("overview.noSeverity")}</div>
      )}
    </section>
  );
}

export function EcosystemChart({ data }: { data: OverviewData["ecosystems"] }) {
  const { locale, t } = useI18n();
  const reduced = useReducedMotion();
  const max = Math.max(...data.map((item) => item.count), 1);
  const format = new Intl.NumberFormat(locale);

  return (
    <section className="panel ecosystem-panel" aria-labelledby="ecosystem-chart-title">
      <h3 id="ecosystem-chart-title">{t("overview.ecosystems")}</h3>
      <p className="chart-caption">{t("overview.ecosystemScope")}</p>
      {data.length ? (
        <ol className="ecosystem-ranking">
          {data.map((item, index) => (
            <li className="ecosystem-row" key={item.name}>
              <span className="ecosystem-rank" aria-hidden="true">
                {String(index + 1).padStart(2, "0")}
              </span>
              <div className="ecosystem-detail">
                <div className="ecosystem-label">
                  <span>{item.name}</span>
                  <strong>{format.format(item.count)}</strong>
                </div>
                {/* Observe the stable track, not a fill with zero intersection area at scaleX(0). */}
                <motion.div
                  className="ecosystem-track"
                  aria-hidden="true"
                  initial="hidden"
                  whileInView="visible"
                  viewport={{ once: true }}
                >
                  <motion.div
                    className="ecosystem-fill"
                    data-ecosystem={item.name}
                    style={{ transformOrigin: "left" }}
                    variants={{
                      hidden: { scaleX: reduced ? item.count / max : 0 },
                      visible: { scaleX: item.count / max },
                    }}
                    transition={{ duration: reduced ? 0 : 0.65, delay: reduced ? 0 : index * 0.07 }}
                  />
                </motion.div>
              </div>
            </li>
          ))}
        </ol>
      ) : (
        <div className="empty-state">{t("overview.noEcosystems")}</div>
      )}
    </section>
  );
}

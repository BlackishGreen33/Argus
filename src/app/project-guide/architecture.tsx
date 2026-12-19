"use client";

import { Files, Globe, KeyRound, Layers, type LucideIcon, Radio, Server, Workflow } from "lucide-react";
import { useState } from "react";

import { useI18n } from "@/i18n";

import styles from "./architecture.module.css";

type Bounds = [x: number, y: number, width: number, height: number];
type Route = [path: string, labelX: number, labelY: number];

interface NodeProps {
  box: Bounds;
  title: string;
  note: string;
  icon?: LucideIcon;
  kind?: "primary" | "database" | "source";
}

function Service({ box: [x, y, w, h], title, note, icon: Icon, kind }: NodeProps) {
  const db = kind === "database";
  const center = !Icon || w < 190;
  const offset = center ? w / 2 : 52;
  const baseline = h / 2 + (db ? 5 : 0);
  return (
    <g transform={`translate(${x} ${y})`} className={kind === "primary" ? styles.primary : styles.node}>
      {db ? (
        <g className={styles.shape}>
          <path d={`M0 10 V${h - 10} a${w / 2} 10 0 0 0 ${w} 0 V10`} />
          <ellipse cx={w / 2} cy={10} rx={w / 2} ry={10} />
        </g>
      ) : kind === "source" ? (
        <path className={styles.shape} d={`M0 0H${w - 18}l18 18V${h}H0Z M${w - 18} 0v18h18`} />
      ) : (
        <rect className={styles.shape} width={w} height={h} rx={9} />
      )}
      {!center && Icon && <Icon x={18} y={baseline - 11} size={22} strokeWidth={1.7} />}
      <g textAnchor={center ? "middle" : "start"}>
        <text x={offset} y={baseline - 5} className={styles.name}>
          {title}
        </text>
        <text x={offset} y={baseline + 17} className={styles.detail}>
          {note}
        </text>
      </g>
    </g>
  );
}

type Flow = "all" | "import" | "review";

function SystemMap({ compact, flow }: { compact: boolean; flow: Flow }) {
  const { t } = useI18n();
  const importing = flow === "import";
  const reviewing = flow === "review";
  const marker = compact ? "arrow-small" : "arrow";
  const edge = (visible: boolean, [d, x, y]: Route, label: string, both = false, optional = false) => (
    <g className={styles.edge} opacity={flow === "all" || visible ? 1 : 0.16}>
      <path
        d={d}
        markerStart={both ? `url(#${marker})` : undefined}
        markerEnd={`url(#${marker})`}
        strokeDasharray={optional ? "5 4" : undefined}
      />
      {label && (flow === "all" || visible) && (
        <text x={x} y={y} textAnchor="middle">
          {label}
        </text>
      )}
    </g>
  );

  return (
    <svg
      className={compact ? styles.compact : styles.wide}
      viewBox={compact ? "0 0 336 532" : "0 0 1080 400"}
      aria-hidden="true"
    >
      <defs>
        <marker
          id={marker}
          viewBox="0 0 10 10"
          refX={9}
          refY={5}
          markerWidth={6}
          markerHeight={6}
          orient="auto-start-reverse"
        >
          <path d="M0 0L10 5L0 10L2.5 5Z" fill="var(--route)" />
        </marker>
      </defs>
      <g transform={compact ? "translate(8 127)" : "translate(330 18)"}>
        <rect className={styles.boundary} width={compact ? 320 : 390} height={compact ? 164 : 364} rx={12} />
        <text x={20} y={29} className={styles.name}>
          Vercel Web
        </text>
        <text x={compact ? 300 : 370} y={29} textAnchor="end" className={styles.muted}>
          Next.js
        </text>
        <text x={compact ? 160 : 195} y={compact ? 143 : 339} textAnchor="middle">
          <tspan fontWeight={600}>Demo</tspan>
          <tspan dx={10} className={styles.muted}>
            {t("help.project.demo")}
          </tspan>
        </text>
      </g>
      {edge(true, compact ? ["M82 72V127", 82, 104] : ["M236 103H355", 295, 93], "/api")}
      {edge(importing, compact ? ["M254 72V127", 254, 104] : ["M236 276H355", 295, 266], t("help.project.parse"))}
      {edge(true, compact ? ["M82 291V346", 82, 323] : ["M695 81H755V52H841", 796, 42], t("help.project.verify"))}
      {edge(
        reviewing,
        compact ? ["M150 291V311H163V437H82V458", 99, 431] : ["M695 106H778V148H841", 809, 137],
        t("help.project.read"),
        true,
        true,
      )}
      {edge(
        true,
        compact ? ["M253 291V344", 253, 322] : ["M695 133H741V228H841", 790, 217],
        compact && importing ? t("help.project.merge") : t("help.project.write"),
        true,
      )}
      {edge(
        importing,
        compact ? ["M150 203H186", 168, 193] : ["M525 147V235", 578, 195],
        compact ? "" : t("help.project.run"),
      )}
      {!compact && edge(importing, ["M695 265H841", 770, 255], t("help.project.merge"))}
      {edge(
        importing,
        compact ? ["M185 291V311H173V437H253V458", 242, 431] : ["M695 303H730V346H841", 785, 335],
        t("help.project.jobs"),
        true,
        true,
      )}
      <Service
        box={compact ? [8, 12, 148, 60] : [28, 61, 208, 86]}
        title={t("help.project.workbench")}
        note="Triage / Overview"
        icon={Globe}
      />
      <Service
        box={compact ? [180, 12, 148, 60] : [28, 233, 208, 86]}
        title={t("help.project.sources")}
        note="comp.sql + vul.sql"
        kind="source"
        icon={Files}
      />
      <Service
        box={compact ? [18, 170, 132, 66] : [355, 65, 340, 82]}
        title="Go API"
        note={t("help.project.go")}
        kind={importing ? undefined : "primary"}
        icon={Server}
      />
      <Service
        box={compact ? [186, 170, 132, 66] : [355, 235, 340, 82]}
        title={t("help.project.processor")}
        note={t("help.project.stage")}
        kind={importing ? "primary" : undefined}
        icon={Workflow}
      />
      <Service
        box={compact ? [8, 346, 148, 64] : [841, 16, 211, 72]}
        title="Supabase Auth"
        note={t("help.project.auth")}
        icon={KeyRound}
      />
      <Service
        box={compact ? [180, 344, 148, 71] : [841, 204, 211, 84]}
        title="Supabase Postgres"
        note={t("help.project.db")}
        kind="database"
      />
      <Service
        box={compact ? [8, 458, 148, 62] : [841, 112, 211, 72]}
        title="Upstash Redis"
        note={t("help.project.cache")}
        icon={Layers}
      />
      <Service
        box={compact ? [180, 458, 148, 62] : [841, 310, 211, 72]}
        title="Upstash QStash"
        note={t("help.project.queue")}
        icon={Radio}
      />
    </svg>
  );
}

export function Architecture() {
  const { t } = useI18n();
  const [flow, setFlow] = useState<Flow>("all");
  const captions = { all: "overviewText", import: "importText", review: "reviewText" };
  return (
    <figure id="architecture" aria-labelledby="architecture-title" className={styles.figure}>
      <div className={styles.controls}>
        <h2 id="architecture-title">{t("help.project.architecture")}</h2>
        <div className={styles.choices} role="group" aria-label={t("help.project.paths")}>
          {(["all", "import", "review"] as const).map((item) => (
            <button type="button" key={item} aria-pressed={flow === item} onClick={() => setFlow(item)}>
              {t(`help.project.${item}`)}
            </button>
          ))}
        </div>
      </div>
      <div className={styles.plot} role="img" aria-label={t("help.project.mapAlt")}>
        <SystemMap compact={false} flow={flow} />
        <SystemMap compact flow={flow} />
      </div>
      <figcaption aria-live="polite">{t(`help.project.${captions[flow]}`)}</figcaption>
    </figure>
  );
}

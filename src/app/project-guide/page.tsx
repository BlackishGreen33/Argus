"use client";

import { ArrowLeft, ArrowUpRight, Database, Globe, Layers, Radio, Server, ShieldCheck } from "lucide-react";
import Link from "next/link";
import { type CSSProperties, useEffect } from "react";

import { ARGUS_REPO_URL, STORAGE_KEYS } from "@/constants/app";
import { THEME_OPTIONS } from "@/constants/theme";
import { useI18n } from "@/i18n";

export default function ProjectGuidePage() {
  const { t } = useI18n();
  const title = t("help.project.title");
  useEffect(() => {
    document.title = `${title} | Argus`;
    const theme = localStorage.getItem(STORAGE_KEYS.theme);
    if (theme && THEME_OPTIONS.some(({ id }) => id === theme)) document.documentElement.dataset.theme = theme;
  }, [title]);

  const services = [
    { name: t("help.project.workbench"), detail: t("help.project.client"), icon: Globe, bounds: [26, 153, 235, 110] },
    {
      name: "Vercel Web",
      detail: t("help.project.web"),
      icon: Server,
      bounds: [343, 81, 298, 320],
      embedded: [
        [t("help.project.sources"), t("help.project.sourcesBody")],
        ["Demo", t("help.project.demo")],
      ],
    },
    { name: "Supabase Auth", detail: t("help.project.auth"), icon: ShieldCheck, bounds: [746, 24, 228, 94] },
    { name: "Supabase Postgres", detail: t("help.project.storage"), icon: Database, bounds: [746, 132, 228, 110] },
    { name: "Upstash Redis", detail: t("help.project.cache"), icon: Layers, bounds: [746, 256, 228, 92] },
    { name: "Upstash QStash", detail: t("help.project.queue"), icon: Radio, bounds: [746, 365, 228, 96] },
  ];

  return (
    <>
      <header className="border-b border-(--app-line) bg-(--app-surface)">
        <div className="mx-auto flex min-h-12 max-w-6xl items-center justify-between gap-4 px-4 sm:px-8">
          <strong translate="no" className="text-base font-semibold">
            Argus
          </strong>
          <Link
            href="/"
            prefetch={false}
            className="inline-flex min-h-10 items-center gap-1.5 text-sm text-(--app-ink-soft) hover:text-(--accent-deep) pointer-coarse:min-h-11"
          >
            <ArrowLeft size={16} aria-hidden /> {t("help.project.back")}
          </Link>
        </div>
      </header>
      <main className="mx-auto max-w-6xl px-4 pt-9 pb-16 sm:px-8 sm:pt-12">
        <h1 className="text-3xl font-semibold tracking-tight">{title}</h1>
        <p className="mt-2 max-w-prose leading-relaxed text-(--app-ink-soft)">{t("help.project.description")}</p>

        <section aria-labelledby="project-architecture" className="mt-8 space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-x-4">
            <h2 id="project-architecture" className="text-xl font-semibold">
              {t("help.project.architecture")}
            </h2>
            <a
              href={`${ARGUS_REPO_URL}/blob/main/README.md#部署到-vercel`}
              target="_blank"
              rel="noreferrer"
              className="inline-flex min-h-9 items-center gap-1.5 text-sm text-(--accent-deep) underline-offset-4 hover:underline pointer-coarse:min-h-11"
            >
              {t("help.project.deployment")} <ArrowUpRight size={16} aria-hidden />
            </a>
          </div>
          <figure
            aria-labelledby="project-architecture"
            className="overflow-hidden rounded-xl border border-(--app-line) bg-(--app-surface)"
          >
            <div className="relative lg:h-[30rem]">
              <svg
                viewBox="0 0 1000 480"
                preserveAspectRatio="none"
                aria-hidden="true"
                className="absolute inset-0 hidden size-full text-(--app-ink-soft) lg:block"
              >
                <g fill="none" stroke="currentColor" strokeWidth="1.25" opacity="0.7">
                  <path d="M261 202H343 M641 134H681V68H746 M641 168H698V182H746" />
                  <path d="M641 212H706V302H746 M641 251H680V408H746" strokeDasharray="5 5" />
                </g>
              </svg>
              <ul className="grid list-none gap-2.5 p-3 sm:grid-cols-2 sm:p-4 lg:block lg:p-0">
                {services.map(({ name, detail, icon: Icon, embedded, bounds: [x, y, width, height] }) => (
                  <li
                    key={name}
                    style={
                      {
                        "--x": `${x / 10}%`,
                        "--y": `${(y / 480) * 100}%`,
                        "--w": `${width / 10}%`,
                        "--h": `${(height / 480) * 100}%`,
                      } as CSSProperties
                    }
                    className="rounded-lg border border-(--app-line) bg-(--app-canvas) p-3 lg:absolute lg:top-(--y) lg:left-(--x) lg:min-h-(--h) lg:w-(--w)"
                  >
                    <div className="flex items-start gap-2 font-semibold">
                      <Icon size={16} aria-hidden className="mt-0.5 shrink-0 text-(--accent-deep)" />
                      <span>{name}</span>
                    </div>
                    <p className="mt-1 text-sm leading-snug text-(--app-ink-soft)">{detail}</p>
                    {embedded && (
                      <dl className="mt-3 space-y-3 border-t border-(--app-line) pt-3 text-sm">
                        {embedded.map(([label, body]) => (
                          <div key={label}>
                            <dt className="font-semibold">{label}</dt>
                            <dd className="mt-0.5 leading-snug text-(--app-ink-soft)">{body}</dd>
                          </div>
                        ))}
                      </dl>
                    )}
                  </li>
                ))}
              </ul>
            </div>
            <figcaption className="border-t border-(--app-line) px-4 py-4 text-sm leading-relaxed text-(--app-ink-soft) sm:px-6">
              {t("help.project.boundaries")}
            </figcaption>
          </figure>
        </section>

        <div className="mt-9 grid gap-8 lg:grid-cols-2 lg:gap-10">
          <section aria-labelledby="project-highlights" className="space-y-3">
            <h2 id="project-highlights" className="text-xl font-semibold">
              {t("help.project.highlights")}
            </h2>
            <dl className="grid gap-3 text-sm">
              {[
                ["help.project.preview", "help.project.previewBody"],
                ["help.project.audit", "help.project.auditBody"],
              ].map(([label, detail]) => (
                <div key={label}>
                  <dt className="font-semibold">{t(label)}</dt>
                  <dd className="mt-1 leading-relaxed text-(--app-ink-soft)">{t(detail)}</dd>
                </div>
              ))}
            </dl>
          </section>
          <section aria-labelledby="project-walkthrough" className="space-y-3">
            <h2 id="project-walkthrough" className="text-xl font-semibold">
              {t("help.project.walkthrough")}
            </h2>
            <p className="text-sm leading-relaxed text-(--app-ink-soft)">{t("help.project.walkthroughBody")}</p>
          </section>
        </div>
      </main>
    </>
  );
}

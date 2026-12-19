"use client";

import { ArrowLeft, ArrowUpRight, FileClock, GitMerge, ScanSearch } from "lucide-react";
import Link from "next/link";
import { useEffect } from "react";

import { ARGUS_REPO_URL, STORAGE_KEYS } from "@/constants/app";
import { THEME_OPTIONS } from "@/constants/theme";
import { useI18n } from "@/i18n";

import { Architecture } from "./architecture";

export default function ProjectGuidePage() {
  const { t } = useI18n();
  const pageTitle = t("help.project.title");

  useEffect(() => {
    const theme = localStorage.getItem(STORAGE_KEYS.theme);
    if (theme && THEME_OPTIONS.some(({ id }) => id === theme)) document.documentElement.dataset.theme = theme;
  }, []);

  return (
    <>
      <title>{`${pageTitle} | Argus`}</title>
      <meta name="description" content={t("help.project.overviewText")} />
      <header className="border-b border-(--app-line) bg-(--app-surface)">
        <div className="mx-auto flex min-h-14 max-w-[1136px] flex-wrap items-center justify-between gap-x-3 px-4 text-[14px] sm:px-7">
          <div className="flex items-center gap-3">
            <Link
              href="/"
              prefetch={false}
              className="flex min-h-11 items-center text-[16px] font-semibold"
              translate="no"
            >
              Argus
            </Link>
            <h1 className="border-l border-(--app-line) pl-3 text-(--app-ink-soft)">{pageTitle}</h1>
          </div>
          <Link
            href="/"
            prefetch={false}
            className="inline-flex min-h-11 min-w-11 items-center justify-center gap-1.5 text-(--app-ink-soft) hover:text-(--accent-deep)"
          >
            <ArrowLeft size={16} aria-hidden /> <span className="max-[359px]:sr-only">{t("help.project.back")}</span>
          </Link>
        </div>
      </header>
      <main className="mx-auto max-w-[1136px] px-4 pt-5 pb-12 sm:px-7 sm:pt-8">
        <Architecture />
        <section aria-labelledby="highlights" className="mt-8">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h2 id="highlights" className="text-[20px] font-semibold tracking-tight">
              {t("help.project.highlights")}
            </h2>
            <a
              href={`${ARGUS_REPO_URL}/blob/main/README.md#部署到-vercel`}
              target="_blank"
              rel="noreferrer"
              className="inline-flex min-h-11 items-center gap-1.5 text-[14px] font-medium text-(--accent-deep) underline-offset-4 hover:underline"
            >
              {t("help.project.deployment")} <ArrowUpRight size={16} aria-hidden />
            </a>
          </div>
          <div className="mt-3 grid gap-6 border-y border-(--app-line) py-6 md:grid-cols-3 md:gap-0 md:divide-x md:divide-(--app-line)">
            {[
              {
                icon: ScanSearch,
                title: "matches",
                body: "matchBody",
                detail: "scope",
                source: "decisionLink",
                href: `${ARGUS_REPO_URL}/blob/93600f44601214657bd4e52f932fc535e6bf8c70/docs/decisions.md`,
              },
              {
                icon: GitMerge,
                title: "preview",
                body: "previewBody",
                detail: "missing",
                source: "importLink",
                href: "https://www.postgresql.org/docs/current/sql-insert.html#SQL-ON-CONFLICT",
              },
              {
                icon: FileClock,
                title: "audit",
                body: "auditBody",
                detail: "history",
                source: "auditLink",
                href: "https://martinfowler.com/eaaDev/AuditLog.html",
              },
            ].map(({ icon: Icon, title, body, detail, source, href }) => (
              <section
                key={title}
                className="flex flex-col gap-2.5 text-[14px] leading-[1.7] md:px-6 md:first:pl-0 md:last:pr-0"
              >
                <h3 className="flex items-center gap-2 text-[16px] font-semibold">
                  <Icon size={19} aria-hidden className="shrink-0 text-(--accent-deep)" />
                  {t(`help.project.${title}`)}
                </h3>
                <p>{t(`help.project.${body}`)}</p>
                <p className="text-(--app-ink-soft)">{t(`help.project.${detail}`)}</p>
                <a
                  href={href}
                  target="_blank"
                  rel="noreferrer"
                  className="mt-auto inline-flex min-h-11 items-center gap-1 self-start font-medium text-(--accent-deep) underline-offset-4 hover:underline"
                >
                  {t(`help.project.${source}`)} <ArrowUpRight size={15} aria-hidden className="shrink-0" />
                </a>
              </section>
            ))}
          </div>
        </section>
        <footer className="mt-5 flex flex-wrap gap-x-4 gap-y-1 text-[14px] leading-relaxed">
          <h2 className="font-semibold">{t("help.project.walkthrough")}</h2>
          <p className="text-(--app-ink-soft)">{t("help.project.walkthroughBody")}</p>
        </footer>
      </main>
    </>
  );
}

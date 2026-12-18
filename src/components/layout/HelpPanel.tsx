"use client";

import { ArrowDown, ArrowUpRight, BookOpen, Keyboard } from "lucide-react";
import { useReducedMotion } from "motion/react";
import type React from "react";

import { Button } from "@/components/ui/button";
import { Separator } from "@/components/ui/separator";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { ARGUS_REPO_URL } from "@/constants/app";
import { useI18n } from "@/i18n";

export type HelpTopic = "help" | "project";

interface HelpPanelProps {
  topic: HelpTopic;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  triggerRef: React.RefObject<HTMLButtonElement | null>;
}

export const HelpPanel: React.FC<HelpPanelProps> = ({ topic, open, onOpenChange, triggerRef }) => {
  const { t } = useI18n();
  const isProject = topic === "project";
  const transition = useReducedMotion() ? { duration: 0 } : undefined;
  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent
        side="right"
        className="help-panel"
        transition={transition}
        exitTransition={transition}
        onCloseAutoFocus={(event) => {
          event.preventDefault();
          if (triggerRef.current?.isConnected) triggerRef.current.focus({ preventScroll: true });
        }}
      >
        <SheetHeader>
          <SheetTitle>{t(isProject ? "help.project.title" : "help.title")}</SheetTitle>
          <SheetDescription>{t(isProject ? "help.project.description" : "help.description")}</SheetDescription>
        </SheetHeader>
        {isProject ? (
          <ProjectGuide />
        ) : (
          <div className="help-body">
            <section>
              <div className="help-heading">
                <Keyboard size={16} /> {t("help.shortcuts")}
              </div>
              <p>
                <kbd>{t("help.modifier")}</kbd> + <kbd>{t("help.keyK")}</kbd> {t("help.shortcutsOpen")}{" "}
                <kbd>{t("help.keyEsc")}</kbd> {t("help.shortcutsClose")}
              </p>
            </section>
            <section>
              <div className="help-heading">
                <BookOpen size={16} /> {t("help.searchDifference")}
              </div>
              <p>{t("help.searchDifferenceBody")}</p>
            </section>
            <section>
              <div className="help-heading">{t("help.listActions")}</div>
              <p>{t("help.listActionsBody")}</p>
            </section>
            <section>
              <div className="help-heading">{t("help.statusDefinition")}</div>
              <p>{t("help.statusDefinitionBody")}</p>
            </section>
            <Separator />
            <div className="help-links">
              <Button variant="outline" asChild>
                <a href="/api/docs" target="_blank" rel="noreferrer">
                  <BookOpen size={15} /> {t("help.apiDocs")} <ArrowUpRight size={14} />
                </a>
              </Button>
              <Button variant="outline" asChild>
                <a href={`${ARGUS_REPO_URL}/blob/main/README.md`} target="_blank" rel="noreferrer">
                  <BookOpen size={15} /> {t("help.readme")} <ArrowUpRight size={14} />
                </a>
              </Button>
            </div>
          </div>
        )}
      </SheetContent>
    </Sheet>
  );
};

function ProjectGuide() {
  const { t } = useI18n();

  return (
    <div className="help-body project-guide">
      <section aria-labelledby="project-architecture">
        <h3 id="project-architecture" className="help-heading">
          {t("help.project.architecture")}
        </h3>
        <ol className="project-flow" role="list">
          <li>
            <strong>{t("help.project.workbench")}</strong>
            <span translate="no">Triage · Components · Overview</span>
          </li>
          <li>
            <ArrowDown size={14} aria-hidden="true" className="project-flow-arrow" />
            <strong translate="no">Next.js route.go → Go API</strong>
            <span>{t("help.project.auth")}</span>
          </li>
          <li>
            <ArrowDown size={14} aria-hidden="true" className="project-flow-arrow" />
            <strong translate="no">Supabase Postgres</strong>
            <span>{t("help.project.storage")}</span>
          </li>
        </ol>
        <p>{t("help.project.demo")}</p>
      </section>
      <section aria-labelledby="project-highlights">
        <h3 id="project-highlights" className="help-heading">
          {t("help.project.highlights")}
        </h3>
        <dl className="project-highlights">
          <div>
            <dt>{t("help.project.preview")}</dt>
            <dd>{t("help.project.previewBody")}</dd>
          </div>
          <div>
            <dt>{t("help.project.audit")}</dt>
            <dd>{t("help.project.auditBody")}</dd>
          </div>
        </dl>
      </section>
      <section aria-labelledby="project-walkthrough">
        <h3 id="project-walkthrough" className="help-heading">
          {t("help.project.walkthrough")}
        </h3>
        <p>{t("help.project.walkthroughBody")}</p>
      </section>
    </div>
  );
}

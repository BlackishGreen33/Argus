"use client";

import { ArrowUpRight, Pencil } from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { CopyButton } from "@/components/ui/copy-button";
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { useI18n } from "@/i18n";
import type { ComponentRecord } from "@/types/domain";
import { formatDate } from "@/utils/format";

export function ComponentDrawer({
  component,
  onClose,
  onEdit,
  onRestoreFocus,
}: {
  component: ComponentRecord;
  onClose: () => void;
  onEdit?: () => void;
  onRestoreFocus: () => void;
}) {
  const { locale, t } = useI18n();
  const empty = t("triage.noValue");
  const type = component.type?.toLowerCase();
  const typeLabel =
    type && ["maven", "npm", "pypi", "golang"].includes(type) ? t(`components.type.${type}`) : component.type || empty;
  const repository = component.repository && URL.canParse(component.repository) ? new URL(component.repository) : null;
  const repositoryUrl = repository && ["https:", "http:"].includes(repository.protocol) ? repository.href : null;
  const fields: Array<[string, string | null | undefined]> = [
    ["components.vendor", component.vendor],
    ["components.license", component.license],
    ["components.language", component.language],
    ["components.sourceStatus", t(component.sourceMissing ? "components.sourceMissing" : "components.sourceAvailable")],
    ["components.publishDate", formatDate(component.publishDate, locale, empty)],
    ["components.recordTime", formatDate(component.recordTime, locale, empty)],
  ];

  return (
    <Sheet open onOpenChange={(open) => !open && onClose()}>
      <SheetContent
        className="argus-drawer-sheet component-detail-sheet p-0"
        aria-describedby="component-drawer-description"
        onCloseAutoFocus={(event) => {
          event.preventDefault();
          onRestoreFocus();
        }}
      >
        <SheetHeader>
          <div className="component-detail-meta">
            <Badge variant="secondary">{typeLabel}</Badge>
            <span translate="no">{component.version}</span>
          </div>
          <SheetTitle className="component-detail-title" translate="no">
            {component.name}
          </SheetTitle>
          <SheetDescription id="component-drawer-description" className="sr-only">
            {t("components.detailsDescription", { name: component.name })}
          </SheetDescription>
        </SheetHeader>
        <div className="drawer-scroll component-detail-body">
          <dl className="component-detail-fields">
            {(["purl", "cpe"] as const).map((key) => (
              <div className="component-detail-field component-detail-full" key={key}>
                <dt>
                  {t(`components.${key}`)}
                  {component[key] && (
                    <CopyButton
                      value={component[key]}
                      aria-label={t("components.copyField", { field: key.toUpperCase() })}
                    />
                  )}
                </dt>
                <dd className="component-identifier" translate="no">
                  {component[key] || empty}
                </dd>
              </div>
            ))}
            {fields.map(([label, value]) => (
              <div className="component-detail-field" key={label}>
                <dt>{t(label)}</dt>
                <dd>{value || empty}</dd>
              </div>
            ))}
            <div className="component-detail-field component-detail-full">
              <dt>{t("components.repository")}</dt>
              <dd>
                {repositoryUrl ? (
                  <a href={repositoryUrl} target="_blank" rel="noopener noreferrer" className="component-repository">
                    <span translate="no">{component.repository}</span>
                    <ArrowUpRight size={15} aria-hidden="true" />
                  </a>
                ) : (
                  component.repository || empty
                )}
              </dd>
            </div>
            <div className="component-detail-field component-detail-full">
              <dt>{t("components.description")}</dt>
              <dd className="component-description" translate="no">
                {component.description || empty}
              </dd>
            </div>
          </dl>
        </div>
        <SheetFooter className="drawer-actions sm:flex-row">
          {onEdit && (
            <Button className="flex-1" onClick={onEdit}>
              <Pencil size={16} />
              {t("action.editComponent")}
            </Button>
          )}
          <Button variant="outline" className="flex-1" onClick={onClose}>
            {t("action.close")}
          </Button>
        </SheetFooter>
      </SheetContent>
    </Sheet>
  );
}

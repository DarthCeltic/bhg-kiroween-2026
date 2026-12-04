import "./brand-identity.css";
import type { ReactNode } from "react";
import classicMark from "../../assets/brand/seasons/bhg-classic.png";

export type BHGApplicationName = "commitments" | "continuity";

export function getBHGWorkbenchHref(app: BHGApplicationName): string {
  if (typeof window === "undefined") return `/${app}/?view=workbench`;

  // Source Vite apps use strict sibling ports; the embedded host uses app path prefixes.
  const currentPort = window.location.port;
  const targetPort = currentPort === "5173" || currentPort === "5174"
    ? (app === "commitments" ? "5173" : "5174")
    : currentPort === "4173" || currentPort === "4174"
      ? (app === "commitments" ? "4173" : "4174")
      : "";

  if (targetPort) {
    const target = new URL(window.location.href);
    target.port = targetPort;
    target.pathname = "/";
    target.search = "?view=workbench";
    target.hash = "";
    return target.toString();
  }

  return `/${app}/?view=workbench`;
}

export function installBHGTabIcon(): void {
  if (typeof document === "undefined") return;
  let icon = document.querySelector<HTMLLinkElement>('link[rel~="icon"]');
  if (!icon) {
    icon = document.createElement("link");
    icon.rel = "icon";
    document.head.append(icon);
  }
  icon.type = "image/png";
  icon.href = classicMark;
}

export function BrandIdentity({
  href,
  label,
  className = "",
  ariaLabel,
}: {
  href: string;
  label: string;
  className?: string;
  ariaLabel?: string;
}) {
  const identityClassName = ["bhg-brand-identity", className].filter(Boolean).join(" ");
  const accessibleName = ariaLabel ?? `BHG ${label} home`;

  return (
    <a className={identityClassName} href={href} aria-label={accessibleName}>
      <span className="bhg-brand-symbol" aria-hidden="true">
        <img src={classicMark} alt="" />
      </span>
      <span className="bhg-brand-copy">
        <small>{label}</small>
      </span>
    </a>
  );
}

export type BHGActionIconName = "note" | "plan" | "share" | "document" | "edit" | "arrow";

const ACTION_ICON_CONTENT: Record<BHGActionIconName, ReactNode> = {
  note: <><path d="M5 4.5h14v15H8l-3 3z" /><path d="M8.5 9h7M8.5 13h7" /></>,
  plan: <><rect x="4.5" y="4.5" width="15" height="15" rx="2" /><path d="m8 11.5 2 2 5-5M8 16h7" /></>,
  share: <><circle cx="6" cy="12" r="2.4" /><circle cx="18" cy="6" r="2.4" /><circle cx="18" cy="18" r="2.4" /><path d="m8.2 10.9 7.6-3.8M8.2 13.1l7.6 3.8" /></>,
  document: <><path d="M6 3.5h8l4 4v13H6z" /><path d="M14 3.5v4h4M8.5 12h7M8.5 16h7" /></>,
  edit: <><path d="m4 16.5-.8 4.3 4.3-.8L19 8.5 15.5 5z" /><path d="m13.8 6.7 3.5 3.5" /></>,
  arrow: <><path d="M4.5 12h14" /><path d="m13 6.5 5.5 5.5-5.5 5.5" /></>,
};

export function BHGActionIcon({ name }: { name: BHGActionIconName }) {
  return (
    <svg className="bhg-action-icon" viewBox="0 0 24 24" focusable="false" aria-hidden="true">
      {ACTION_ICON_CONTENT[name]}
    </svg>
  );
}

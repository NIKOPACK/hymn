import type { SVGProps } from "react";

type IconProps = SVGProps<SVGSVGElement>;

const baseSvgProps = {
  viewBox: "0 0 20 20",
  fill: "none",
  stroke: "currentColor",
  strokeWidth: 1.5,
  strokeLinecap: "round" as const,
  strokeLinejoin: "round" as const,
  "aria-hidden": true as const,
};

export function DeskIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <rect x="2.5" y="3.5" width="15" height="10" rx="1.75" />
      <path d="M6.5 16.5h7" />
      <path d="M10 13.5v3" />
    </svg>
  );
}

export function ArenaIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <circle cx="5.5" cy="5" r="2" />
      <circle cx="5.5" cy="15" r="2" />
      <circle cx="14.5" cy="10" r="2" />
      <path d="M7.5 5h2a2.5 2.5 0 0 1 2.5 2.5v5a2.5 2.5 0 0 1-2.5 2.5h-2" />
      <path d="M12 10h.5" />
    </svg>
  );
}

export function SettingsIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <circle cx="10" cy="10" r="2.75" />
      <path d="M10 2.5v2M10 15.5v2M2.5 10h2M15.5 10h2M4.7 4.7l1.4 1.4M13.9 13.9l1.4 1.4M15.3 4.7l-1.4 1.4M6.1 13.9l-1.4 1.4" />
    </svg>
  );
}

export function ChevronDownIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <path d="M5.5 7.75 10 12.25l4.5-4.5" />
    </svg>
  );
}

export function PlusIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <path d="M10 4.5v11M4.5 10h11" />
    </svg>
  );
}

export function LinkIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <path d="M8.25 11.75 11.75 8.25" />
      <path d="M6.75 9.25 5.25 10.75a2.83 2.83 0 0 0 4 4l1.5-1.5" />
      <path d="M13.25 10.75l1.5-1.5a2.83 2.83 0 0 0-4-4l-1.5 1.5" />
    </svg>
  );
}

export function CopyIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <rect x="7" y="7" width="9" height="9" rx="1.5" />
      <path d="M4.5 13H4a1.5 1.5 0 0 1-1.5-1.5v-7A1.5 1.5 0 0 1 4 3h7a1.5 1.5 0 0 1 1.5 1.5V5" />
    </svg>
  );
}

export function CheckIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <path d="m4.5 10.5 3.5 3.5 7.5-8" />
    </svg>
  );
}

export function CloseIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <path d="m5.5 5.5 9 9M14.5 5.5l-9 9" />
    </svg>
  );
}

export function CommandIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <path d="M7 7V5a2 2 0 1 0-2 2h10a2 2 0 1 0-2-2v10a2 2 0 1 0 2-2H5a2 2 0 1 0 2 2V7Z" />
    </svg>
  );
}

export function LogOutIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <path d="M8 3.5H4.75A1.25 1.25 0 0 0 3.5 4.75v10.5c0 .69.56 1.25 1.25 1.25H8" />
      <path d="M12.5 13.5 16 10l-3.5-3.5" />
      <path d="M7.5 10H16" />
    </svg>
  );
}

export function ShieldIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <path d="M10 2.75 15.75 5v4.5c0 3.7-2.45 6.85-5.75 7.75-3.3-.9-5.75-4.05-5.75-7.75V5L10 2.75Z" />
      <path d="m7.75 10 1.5 1.5 3-3" />
    </svg>
  );
}

export function KeyIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <circle cx="7" cy="10" r="3" />
      <path d="M10 10h6.5v2.5M14 10v2" />
    </svg>
  );
}

export function UsersIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <circle cx="7.75" cy="7.25" r="2.25" />
      <path d="M3.5 16a4.25 4.25 0 0 1 8.5 0" />
      <circle cx="13.75" cy="8" r="1.75" />
      <path d="M12.75 12.25a3.5 3.5 0 0 1 3.75 3.75" />
    </svg>
  );
}

export function SlidersIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <path d="M4 6h12M4 14h12" />
      <circle cx="7.5" cy="6" r="1.75" fill="currentColor" />
      <circle cx="12.5" cy="14" r="1.75" fill="currentColor" />
    </svg>
  );
}

export function TrashIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <path d="M4.5 5.5h11" />
      <path d="M8 5.5V4h4v1.5" />
      <path d="M6 5.5v10a1 1 0 0 0 1 1h6a1 1 0 0 0 1-1v-10" />
    </svg>
  );
}

export function RefreshIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <path d="M15.5 8.5A5.75 5.75 0 0 0 5 6.5" />
      <path d="M4.5 4v3h3" />
      <path d="M4.5 11.5A5.75 5.75 0 0 0 15 13.5" />
      <path d="M15.5 16v-3h-3" />
    </svg>
  );
}

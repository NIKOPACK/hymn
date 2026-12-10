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

export function GitBranchIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <circle cx="6" cy="5" r="1.75" />
      <circle cx="14" cy="7" r="1.75" />
      <circle cx="6" cy="15" r="1.75" />
      <path d="M6 6.75v6.5" />
      <path d="M14 8.75A4.25 4.25 0 0 1 9.75 13H6" />
    </svg>
  );
}

export function PlayIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <polygon points="6.5,4.5 15.5,10 6.5,15.5" />
    </svg>
  );
}

export function PauseIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <rect x="5.5" y="4.5" width="3" height="11" rx="0.75" />
      <rect x="11.5" y="4.5" width="3" height="11" rx="0.75" />
    </svg>
  );
}

export function MoonIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <path d="M15 12.2A5.75 5.75 0 0 1 7.8 5a5.75 5.75 0 1 0 7.2 7.2Z" />
    </svg>
  );
}

export function SquareIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <rect x="5" y="5" width="10" height="10" rx="1.25" />
    </svg>
  );
}

export function TerminalIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <rect x="2.75" y="3.75" width="14.5" height="12.5" rx="1.5" />
      <path d="m6 8 2.5 2L6 12" />
      <path d="M10.5 12h3.5" />
    </svg>
  );
}

export function CpuIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <rect x="5.5" y="5.5" width="9" height="9" rx="1" />
      <path d="M8 2.75v2.75M12 2.75v2.75M8 14.5v2.75M12 14.5v2.75M2.75 8h2.75M2.75 12h2.75M14.5 8h2.75M14.5 12h2.75" />
    </svg>
  );
}

export function FolderGitIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <path d="M3 5.5A1.5 1.5 0 0 1 4.5 4h3.25l1.5 1.5h6.25A1.5 1.5 0 0 1 17 7v7.5a1.5 1.5 0 0 1-1.5 1.5h-11A1.5 1.5 0 0 1 3 14.5v-9Z" />
      <circle cx="8" cy="11" r="1.25" />
      <circle cx="12.5" cy="9.5" r="1.25" />
      <path d="M9.25 10.6 11.25 9.9" />
    </svg>
  );
}

export function ExternalLinkIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <path d="M11.5 3.5h5v5" />
      <path d="M9.5 10.5 16.5 3.5" />
      <path d="M15.5 11.5v3.5a1.5 1.5 0 0 1-1.5 1.5h-9A1.5 1.5 0 0 1 3.5 15V6A1.5 1.5 0 0 1 5 4.5h3.5" />
    </svg>
  );
}

export function PinIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <path d="M10 17s4.5-4.1 4.5-7.75a4.5 4.5 0 1 0-9 0C5.5 12.9 10 17 10 17Z" />
      <circle cx="10" cy="9.25" r="1.5" />
    </svg>
  );
}

export function ThumbsUpIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <path d="M7.25 9.25v7H4a1 1 0 0 1-1-1v-5a1 1 0 0 1 1-1h3.25Z" />
      <path d="M7.25 9.25 10 3.75a1.5 1.5 0 0 1 1.5 1.5v2.5h3.6a1.5 1.5 0 0 1 1.47 1.79l-.85 4.5a1.5 1.5 0 0 1-1.47 1.21H7.25" />
    </svg>
  );
}

export function ColumnsIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <rect x="3" y="4" width="14" height="12" rx="1.5" />
      <path d="M10 4v12" />
    </svg>
  );
}

export function CodeIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <path d="m7 7-3 3 3 3" />
      <path d="m13 7 3 3-3 3" />
      <path d="m11 5.5-2 9" />
    </svg>
  );
}

export function GlobeIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <circle cx="10" cy="10" r="6.75" />
      <path d="M3.5 10h13" />
      <path d="M10 3.25a10 10 0 0 1 0 13.5" />
      <path d="M10 3.25a10 10 0 0 0 0 13.5" />
    </svg>
  );
}

export function BanIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <circle cx="10" cy="10" r="6.5" />
      <path d="m5.4 5.4 9.2 9.2" />
    </svg>
  );
}

export function EyeIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <path d="M2.5 10s2.75-4.75 7.5-4.75S17.5 10 17.5 10s-2.75 4.75-7.5 4.75S2.5 10 2.5 10Z" />
      <circle cx="10" cy="10" r="2" />
    </svg>
  );
}

export function PencilIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <path d="m13.25 3.75 3 3-9.25 9.25H4v-3l9.25-9.25Z" />
      <path d="m11.25 5.75 3 3" />
    </svg>
  );
}

export function LockIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <rect x="4.5" y="9" width="11" height="7.5" rx="1.5" />
      <path d="M7 9V6.75a3 3 0 0 1 6 0V9" />
    </svg>
  );
}

export function CrownIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <path d="m3.5 15 1-8.5 3.5 3.25L10 4.5l2 5.25 3.5-3.25 1 8.5h-13Z" />
    </svg>
  );
}

export function FolderIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <path d="M3 5.5A1.5 1.5 0 0 1 4.5 4h3.25l1.5 1.5h6.25A1.5 1.5 0 0 1 17 7v7.5a1.5 1.5 0 0 1-1.5 1.5h-11A1.5 1.5 0 0 1 3 14.5v-9Z" />
    </svg>
  );
}

export function ServerIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <rect x="3.5" y="4" width="13" height="5" rx="1.25" />
      <rect x="3.5" y="11" width="13" height="5" rx="1.25" />
      <path d="M6.5 6.5h.01M6.5 13.5h.01" />
    </svg>
  );
}

export function TreeIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <path d="M5.5 3.5v11" />
      <path d="M5.5 7.5h4.5" />
      <path d="M5.5 13h4.5" />
      <rect x="10" y="5.75" width="6.5" height="3.5" rx="1" />
      <rect x="10" y="11.25" width="6.5" height="3.5" rx="1" />
    </svg>
  );
}

export function NetworkIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <circle cx="4.5" cy="6" r="1.75" />
      <circle cx="4.5" cy="14" r="1.75" />
      <circle cx="15.5" cy="10" r="1.75" />
      <path d="M6.25 6.5 13.75 9.5" />
      <path d="M6.25 13.5 13.75 10.5" />
    </svg>
  );
}

export function RotateCcwIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <path d="M4.5 8.5A5.75 5.75 0 1 1 6 14" />
      <path d="M4.5 4.5v4h4" />
    </svg>
  );
}

export function ChevronRightIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <path d="M7.75 5.5 12.25 10l-4.5 4.5" />
    </svg>
  );
}

export function DatabaseIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <ellipse cx="10" cy="5.5" rx="5.5" ry="2" />
      <path d="M4.5 5.5v9c0 1.1 2.46 2 5.5 2s5.5-.9 5.5-2v-9" />
      <path d="M4.5 10c0 1.1 2.46 2 5.5 2s5.5-.9 5.5-2" />
    </svg>
  );
}

export function BoxIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <path d="M10 3 16.5 6.5v7L10 17l-6.5-3.5v-7L10 3Z" />
      <path d="M10 10 16.5 6.5" />
      <path d="M10 10v7" />
      <path d="M10 10 3.5 6.5" />
    </svg>
  );
}

export function LayersIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <polygon points="10,3.25 16.75,6.75 10,10.25 3.25,6.75" />
      <path d="M3.25 10.25 10 13.75l6.75-3.5" />
      <path d="M3.25 13.5 10 17l6.75-3.5" />
    </svg>
  );
}

export function CameraIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <path d="M3.25 7.25A1.5 1.5 0 0 1 4.75 5.75h2l1.25-1.5h4l1.25 1.5h2a1.5 1.5 0 0 1 1.5 1.5v7a1.5 1.5 0 0 1-1.5 1.5h-10.5a1.5 1.5 0 0 1-1.5-1.5v-7Z" />
      <circle cx="10" cy="10.75" r="2.5" />
    </svg>
  );
}

export function LaptopIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <rect x="4" y="4.5" width="12" height="8.5" rx="1.25" />
      <path d="M2.5 15.5h15" />
    </svg>
  );
}

export function FileTextIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <path d="M5.5 3.25h6l3.25 3.25v10.25a1.25 1.25 0 0 1-1.25 1.25h-8a1.25 1.25 0 0 1-1.25-1.25V4.5a1.25 1.25 0 0 1 1.25-1.25Z" />
      <path d="M11.5 3.25V6.5h3.25" />
      <path d="M7 9.75h6M7 12.75h4.5" />
    </svg>
  );
}

export function SmartphoneIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <rect x="6" y="2.75" width="8" height="14.5" rx="1.5" />
      <path d="M8.75 5h2.5" />
      <path d="M9.5 14.75h1" />
    </svg>
  );
}

export function MonitorIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <rect x="2.75" y="3.5" width="14.5" height="9.5" rx="1.25" />
      <path d="M7 16.5h6M10 13v3.5" />
    </svg>
  );
}

export function BugIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <circle cx="10" cy="6.25" r="2" />
      <rect x="6.5" y="8" width="7" height="7.5" rx="3.25" />
      <path d="M6.5 10.5H3.5M16.5 10.5h-3M6.5 13.25l-2.5 1.5M13.5 13.25l2.5 1.5M10 8v7.5" />
    </svg>
  );
}

export function DownloadIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <path d="M10 3.5v8.5" />
      <path d="m6.75 9 3.25 3.25L13.25 9" />
      <path d="M4 15.5h12" />
    </svg>
  );
}

export function VideoIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <rect x="2.75" y="5.5" width="9.75" height="9" rx="1.25" />
      <path d="m12.5 8.5 4.75-2.25v7.5L12.5 11.5" />
    </svg>
  );
}

export function PipelineIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <rect x="2.5" y="7.5" width="4" height="5" rx="1" />
      <rect x="8" y="7.5" width="4" height="5" rx="1" />
      <rect x="13.5" y="7.5" width="4" height="5" rx="1" />
      <path d="M6.5 10H8M12 10h1.5" />
    </svg>
  );
}

export function BellIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <path d="M14.5 13.5H5.5l1.25-2V8.25a3.25 3.25 0 0 1 6.5 0v3.25l1.25 2Z" />
      <path d="M8.5 15.75a1.5 1.5 0 0 0 3 0" />
    </svg>
  );
}

export function ClockIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <circle cx="10" cy="10" r="6.75" />
      <path d="M10 6.25V10l2.5 1.5" />
    </svg>
  );
}

export function LeafIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <path d="M16 4c-5.5 0-10 3.5-10 9.5 0 1.25.5 2.5 2.5 2.5 5 0 8-4.5 7.5-12Z" />
      <path d="M4.5 16.5 11.5 9.5" />
    </svg>
  );
}

export function WrenchIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <path d="M12.75 4.25a3.5 3.5 0 0 0-4.4 4.4L4 13a1.5 1.5 0 0 0 2.1 2.1l4.35-4.35a3.5 3.5 0 0 0 4.4-4.4l-2.1 2.1-2-2 2-2Z" />
    </svg>
  );
}

export function ZapIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <polygon points="11,2.75 4.75,11 9.5,11 9,17.25 15.25,9 10.5,9" />
    </svg>
  );
}

export function GitMergeIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <circle cx="6" cy="5" r="1.75" />
      <circle cx="6" cy="15" r="1.75" />
      <circle cx="14.5" cy="11.5" r="1.75" />
      <path d="M6 6.75v6.5" />
      <path d="M6 7.5a4.5 4.5 0 0 0 4.5 4h2.25" />
    </svg>
  );
}

export function SparkIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <path d="m10 3 1.6 5.4L17 10l-5.4 1.6L10 17l-1.6-5.4L3 10l5.4-1.6L10 3Z" />
    </svg>
  );
}

export function BotIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <path d="M10 3.25V5.5" />
      <circle cx="10" cy="2.75" r="0.75" />
      <rect x="4" y="5.5" width="12" height="10" rx="2" />
      <circle cx="7.75" cy="10" r="0.9" fill="currentColor" />
      <circle cx="12.25" cy="10" r="0.9" fill="currentColor" />
      <path d="M7.5 13h5" />
      <path d="M2.5 10.5H4M16 10.5h1.5" />
    </svg>
  );
}

export function FileCheckIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <path d="M5.5 3.25h6l3.25 3.25v10.25a1.25 1.25 0 0 1-1.25 1.25h-8a1.25 1.25 0 0 1-1.25-1.25V4.5a1.25 1.25 0 0 1 1.25-1.25Z" />
      <path d="M11.5 3.25V6.5h3.25" />
      <path d="m7.25 11.75 1.8 1.8 3.7-3.8" />
    </svg>
  );
}

export function HistoryIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <path d="M4.25 10a5.75 5.75 0 1 0 1.6-4" />
      <path d="M4.25 4.25v3.5h3.5" />
      <path d="M10 6.75V10l2.25 1.5" />
    </svg>
  );
}

export function ArrowUpIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <path d="M10 15.5V4.5" />
      <path d="m5.5 9 4.5-4.5L14.5 9" />
    </svg>
  );
}

export function ArrowDownIcon(props: IconProps) {
  return (
    <svg {...baseSvgProps} {...props}>
      <path d="M10 4.5v11" />
      <path d="m5.5 11 4.5 4.5 4.5-4.5" />
    </svg>
  );
}

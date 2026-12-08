import type { ButtonHTMLAttributes, InputHTMLAttributes, ReactNode, TextareaHTMLAttributes } from "react";
import { Check as CheckIcon, Loader2 } from "lucide-react";

import { cn } from "../lib/utils";

type Variant = "primary" | "outline" | "ghost" | "danger";

interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: Variant;
  size?: "sm" | "md";
  loading?: boolean;
  icon?: ReactNode;
}

const variants: Record<Variant, string> = {
  primary:
    "brand-gradient text-white shadow-[0_8px_24px_-8px_rgba(77,141,255,0.65)] hover:brightness-110 active:brightness-95",
  outline:
    "border border-line bg-card text-body hover:bg-card-hover hover:border-line",
  ghost: "text-dim hover:text-body hover:bg-hover",
  danger:
    "border border-danger/30 bg-danger/10 text-danger hover:bg-danger/20",
};

export function Button({
  variant = "outline",
  size = "md",
  loading,
  icon,
  className,
  children,
  disabled,
  ...rest
}: ButtonProps) {
  return (
    <button
      className={cn(
        "inline-flex shrink-0 items-center justify-center gap-2 whitespace-nowrap rounded-lg font-medium transition-all duration-150 disabled:opacity-45 disabled:pointer-events-none",
        size === "sm" ? "h-8 px-3 text-[13px]" : "h-9 px-4 text-[13.5px]",
        variants[variant],
        className,
      )}
      disabled={disabled || loading}
      {...rest}
    >
      {loading ? <Loader2 size={14} className="animate-spin" /> : icon}
      {children}
    </button>
  );
}

export function Card({
  className,
  children,
}: {
  className?: string;
  children: ReactNode;
}) {
  return (
    <div
      className={cn(
        "rounded-xl border border-line bg-card glass",
        className,
      )}
    >
      {children}
    </div>
  );
}

export function Badge({
  tone = "neutral",
  children,
  className,
}: {
  tone?: "neutral" | "ok" | "warn" | "danger" | "brand";
  children: ReactNode;
  className?: string;
}) {
  const tones = {
    neutral: "border-line bg-hover-weak text-dim",
    ok: "border-ok/25 bg-ok/10 text-ok",
    warn: "border-warn/25 bg-warn/10 text-warn",
    danger: "border-danger/25 bg-danger/10 text-danger",
    brand: "border-brand/30 bg-brand/10 text-brand",
  };
  return (
    <span
      className={cn(
        "inline-flex items-center gap-1 rounded-md border px-2 py-[3px] text-[11.5px] font-medium leading-none",
        tones[tone],
        className,
      )}
    >
      {children}
    </span>
  );
}

export function Switch({
  checked,
  onChange,
  disabled,
}: {
  checked: boolean;
  onChange: (next: boolean) => void;
  disabled?: boolean;
}) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      disabled={disabled}
      onClick={() => onChange(!checked)}
      className={cn(
        "relative h-[20px] w-[36px] shrink-0 rounded-full p-[2px] transition-colors duration-200 disabled:opacity-45",
        checked ? "bg-brand" : "bg-muted/35",
      )}
    >
      <span
        className={cn(
          "block h-[16px] w-[16px] rounded-full bg-white shadow-[0_1px_2px_rgba(0,0,0,0.25)] transition-transform duration-200",
          checked ? "translate-x-[16px]" : "translate-x-0",
        )}
      />
    </button>
  );
}

export function Check({
  checked,
  onChange,
  label,
  hint,
  disabled,
}: {
  checked: boolean;
  onChange: (next: boolean) => void;
  label: string;
  hint?: string;
  disabled?: boolean;
}) {
  return (
    <button
      type="button"
      role="checkbox"
      aria-checked={checked}
      disabled={disabled}
      onClick={() => onChange(!checked)}
      className="group flex w-full items-center gap-2 text-left disabled:opacity-45"
    >
      <span
        className={cn(
          "grid h-[16px] w-[16px] shrink-0 place-items-center rounded-[4px] border transition-colors",
          checked
            ? "border-brand bg-brand"
            : "border-muted/50 bg-transparent group-hover:border-brand/70",
        )}
      >
        {checked && <CheckIcon size={10} className="text-white" strokeWidth={3.5} />}
      </span>
      <span className="min-w-0 text-[12.5px] leading-snug text-body">{label}</span>
      {hint && <Hint text={hint} />}
    </button>
  );
}

export function Hint({ text }: { text: string }) {
  return (
    <span
      title={text}
      className="grid h-[13px] w-[13px] shrink-0 cursor-help select-none place-items-center rounded-full border border-muted/45 text-[9px] leading-none text-muted"
    >
      ?
    </span>
  );
}

export function Field({
  label,
  hint,
  children,
  className,
}: {
  label: string;
  hint?: string;
  children: ReactNode;
  className?: string;
}) {
  return (
    <label className={cn("block", className)}>
      <span className="mb-1.5 flex items-center justify-between text-[12.5px] font-medium text-dim">
        {label}
        {hint && <span className="text-[11.5px] font-normal text-muted">{hint}</span>}
      </span>
      {children}
    </label>
  );
}

const inputBase =
  "w-full rounded-lg border border-line bg-ink/60 px-3 text-[13.5px] text-body outline-none transition-colors placeholder:text-muted focus:border-brand/60 focus:ring-2 focus:ring-brand/15";

export function Input({ className, ...rest }: InputHTMLAttributes<HTMLInputElement>) {
  return <input className={cn(inputBase, "h-9", className)} {...rest} />;
}

export function Textarea({
  className,
  ...rest
}: TextareaHTMLAttributes<HTMLTextAreaElement>) {
  return (
    <textarea
      className={cn(inputBase, "py-2 leading-relaxed resize-none", className)}
      {...rest}
    />
  );
}

export function Spinner({ className }: { className?: string }) {
  return <Loader2 size={16} className={cn("animate-spin text-dim", className)} />;
}

export function Empty({
  icon,
  title,
  desc,
  action,
}: {
  icon: ReactNode;
  title: string;
  desc?: string;
  action?: ReactNode;
}) {
  return (
    <div className="flex flex-col items-center justify-center gap-3 py-16 text-center">
      <div className="grid h-12 w-12 place-items-center rounded-xl border border-line bg-hover-weak text-muted">
        {icon}
      </div>
      <div>
        <div className="text-[14.5px] font-medium text-body">{title}</div>
        {desc && <div className="mt-1 max-w-sm text-[13px] leading-relaxed text-muted">{desc}</div>}
      </div>
      {action}
    </div>
  );
}

export function PageHeader({
  title,
  desc,
  right,
}: {
  title: string;
  desc?: string;
  right?: ReactNode;
}) {
  return (
    <div className="mb-4 flex flex-col gap-3 md:mb-6 md:flex-row md:items-end md:justify-between md:gap-4">
      <div className="min-w-0">
        <h1 className="text-[18px] font-semibold tracking-tight text-body md:text-[20px]">
          {title}
        </h1>
        {desc && (
          <p className="mt-1 text-[12.5px] leading-relaxed text-muted md:text-[13px]">
            {desc}
          </p>
        )}
      </div>
      {right && (
        <div className="flex flex-wrap items-center gap-2 md:shrink-0">{right}</div>
      )}
    </div>
  );
}

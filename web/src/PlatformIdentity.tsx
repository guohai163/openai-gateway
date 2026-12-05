import { useId, useState } from "react";

type Platform = "openai" | "bailian" | "gemini";
type Translate = (key: string) => string;
const platforms: Platform[] = ["openai", "bailian"];

const platformIcons: Record<Platform, string> = {
  openai: "./openai-platform.svg",
  bailian: "./bailian-icon.svg",
  gemini: "./gemini-icon.svg",
};

export function PlatformIdentity({
  platform,
  t,
}: {
  platform: string;
  t: Translate;
}) {
  if (!Object.hasOwn(platformIcons, platform))
    return <span>{platform || "—"}</span>;
  return (
    <span className="platform-identity">
      <img src={platformIcons[platform as Platform]} alt="" aria-hidden="true" />
      <span>{t(platform)}</span>
    </span>
  );
}

export function PlatformIcon({ platform, t }: { platform: string; t: Translate }) {
  if (!Object.hasOwn(platformIcons, platform)) return null;
  const label = t(platform);
  return (
    <img
      className="routing-platform-icon"
      src={platformIcons[platform as Platform]}
      alt={label}
      title={label}
      width={16}
      height={16}
    />
  );
}

export function PlatformSelector({
  value,
  defaultValue = "openai",
  onChange,
  name,
  disabled = false,
  includeGemini = false,
  label,
  t,
}: {
  value?: string;
  defaultValue?: string;
  onChange?: (value: Platform) => void;
  name?: string;
  disabled?: boolean;
  includeGemini?: boolean;
  label: string;
  t: Translate;
}) {
  const id = useId();
  const [selected, setSelected] = useState(defaultValue);
  const current = value ?? selected;
  return (
    <fieldset className="platform-selector" disabled={disabled}>
      <legend>{label}</legend>
      <div className="platform-selector-options">
        {(includeGemini ? [...platforms, "gemini" as const] : platforms).map((platform) => (
          <label className="platform-selector-option" key={platform}>
            <input
              type="radio"
              name={name || id}
              value={platform}
              checked={current === platform}
              onChange={() => {
                setSelected(platform);
                onChange?.(platform);
              }}
            />
            <span className="platform-selector-card">
              <PlatformIdentity platform={platform} t={t} />
            </span>
          </label>
        ))}
      </div>
    </fieldset>
  );
}

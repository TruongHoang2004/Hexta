import { inputClass } from "@/components/primitives";

interface Props {
  id: string;
  value: string;
  disabled: boolean;
  onChange: (value: string) => void;
}

/** Test platform URL field (an https origin such as a Cloudflare quick tunnel); its help text uses `${id}-help`. */
export function TestPlatformURLInput({ id, value, disabled, onChange }: Props) {
  return (
    <input
      id={id}
      type="url"
      inputMode="url"
      autoComplete="off"
      spellCheck={false}
      required
      maxLength={512}
      placeholder="https://your-tunnel.trycloudflare.com"
      aria-describedby={`${id}-help`}
      className={inputClass}
      disabled={disabled}
      value={value}
      onChange={(e) => onChange(e.target.value)}
    />
  );
}

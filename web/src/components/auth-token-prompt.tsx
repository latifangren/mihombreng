import { useEffect, useRef, useState } from "react";
import { RetroBtn } from "@/components/ui/retro-btn";
import {
  AUTH_TOKEN_REQUEST_EVENT,
  type AuthTokenRequestDetail,
} from "@/services/auth";

export function AuthTokenPrompt() {
  const [open, setOpen] = useState(false);
  const [rejected, setRejected] = useState(false);
  const [value, setValue] = useState("");
  const resolveRef = useRef<((token: string | null) => void) | null>(null);
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    const handler = (event: Event) => {
      const detail = (event as CustomEvent<AuthTokenRequestDetail>).detail;
      resolveRef.current = detail.resolve;
      setRejected(detail.rejected);
      setValue("");
      setOpen(true);
    };
    window.addEventListener(AUTH_TOKEN_REQUEST_EVENT, handler);
    return () => window.removeEventListener(AUTH_TOKEN_REQUEST_EVENT, handler);
  }, []);

  useEffect(() => {
    if (open) inputRef.current?.focus();
  }, [open]);

  if (!open) return null;

  const submit = () => {
    const token = value.trim();
    if (!token) return;
    setOpen(false);
    resolveRef.current?.(token);
    resolveRef.current = null;
  };

  const dismiss = () => {
    setOpen(false);
    resolveRef.current?.(null);
    resolveRef.current = null;
  };

  return (
    <div className="fixed inset-0 z-[100] flex items-center justify-center bg-black/70 p-4">
      <div className="w-full max-w-md rounded-[12px] border-2 border-black bg-[#2a2a2a] p-6 text-[#f9f4da] shadow-[0_6px_0_#000]">
        <h2 className="text-lg font-bold uppercase tracking-wide">
          Auth Token Required
        </h2>
        <p className="mt-2 text-sm opacity-80">
          {rejected
            ? "That token was rejected. Check it and try again."
            : "This Mihombreng instance requires an API auth token. On first run it is generated automatically and printed in the service log (logread | grep -i mihombreng) and stored as auth_token in /etc/mihombreng/mihombreng.yaml."}
        </p>
        <input
          ref={inputRef}
          type="password"
          value={value}
          onChange={(e) => setValue(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter") submit();
            if (e.key === "Escape") dismiss();
          }}
          placeholder="Paste auth token"
          className="mt-4 w-full rounded-[8px] border-2 border-black bg-[#1c1c1c] px-3 py-2 text-sm text-[#f9f4da] outline-none placeholder:opacity-40"
        />
        <div className="mt-5 flex items-center gap-3">
          <RetroBtn variant="primary" size="sm" onClick={submit} disabled={!value.trim()}>
            Save &amp; Connect
          </RetroBtn>
          <RetroBtn variant="ghost" size="sm" onClick={dismiss}>
            Cancel
          </RetroBtn>
        </div>
      </div>
    </div>
  );
}

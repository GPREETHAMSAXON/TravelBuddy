import { useEffect, useState } from "react";
import QRCode from "qrcode";
import { api, problemText, refresh, setTokens, signOut, type Schemas } from "../api/client";
import { ErrorBox, Field } from "../ui";

type Step = "password" | "code" | "enrol" | "recovery";

/**
 * Sign-in for staff: password, then the authenticator app. Admin routes need
 * a second factor in production, and the console asks for it everywhere.
 */
export function Login({ onDone }: { onDone: (me: Schemas["User"]) => void }) {
  const [step, setStep] = useState<Step>("password");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [code, setCode] = useState("");
  const [setup, setSetup] = useState<Schemas["MFASetup"] | null>(null);
  const [qr, setQr] = useState("");
  const [codes, setCodes] = useState<string[]>([]);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (setup) void QRCode.toDataURL(setup.otpauthUrl, { width: 220, margin: 1 }).then(setQr);
  }, [setup]);

  async function finish() {
    await refresh(); // the new access token carries the second factor
    const { data, error } = await api().GET("/v1/me");
    if (error || !data) return setError(problemText(error));
    onDone(data);
  }

  async function afterPassword() {
    const { data, error } = await api().GET("/v1/me/mfa");
    if (error || !data) return setError(problemText(error));
    if (data.enabled && data.verifiedForSession) return finish();
    if (data.enabled) return setStep("code");
    const start = await api().POST("/v1/me/mfa/totp");
    if (start.error || !start.data) return setError(problemText(start.error));
    setSetup(start.data);
    setStep("enrol");
  }

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    setError("");
    setBusy(true);
    try {
      if (step === "password") {
        const { data, error } = await api().POST("/v1/auth/login", { body: { email, password } });
        if (error || !data) return setError(problemText(error));
        if (!data.user.roles.includes("admin")) {
          signOut();
          return setError("This account is not a TravelBuddy admin.");
        }
        setTokens(data.accessToken, data.refreshToken);
        await afterPassword();
      } else if (step === "code") {
        const { error } = await api().POST("/v1/auth/mfa/verify", { body: { code: code.trim() } });
        if (error) return setError(problemText(error));
        await finish();
      } else if (step === "enrol") {
        const { data, error } = await api().POST("/v1/me/mfa/totp/confirm", { body: { code: code.trim() } });
        if (error || !data) return setError(problemText(error));
        setCodes(data.recoveryCodes);
        setStep("recovery");
      } else {
        await finish();
      }
    } finally {
      setBusy(false);
    }
  }

  return (
    <form className="panel login" onSubmit={submit}>
      <h1>TravelBuddy admin</h1>
      <p className="muted">Staff only. Every view of identity documents and SOS incidents is recorded.</p>
      {step === "password" && (
        <>
          <Field label="Email">
            <input type="email" autoComplete="username" value={email} onChange={(e) => setEmail(e.target.value)} required />
          </Field>
          <Field label="Password">
            <input type="password" autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} required />
          </Field>
        </>
      )}
      {step === "code" && (
        <Field label="Code from your authenticator app" hint="Or one of your recovery codes (xxxxx-xxxxx).">
          <input inputMode="numeric" autoComplete="one-time-code" autoFocus value={code} onChange={(e) => setCode(e.target.value)} required />
        </Field>
      )}
      {step === "enrol" && setup && (
        <>
          <div className="notice">Admins need an authenticator app (Google Authenticator, Microsoft Authenticator, 1Password…). Scan this, then type the 6-digit code it shows.</div>
          {qr && <img src={qr} alt="QR code for the authenticator app" width={220} height={220} />}
          <p className="muted">
            Can't scan? Enter this key: <code>{setup.secret}</code>
          </p>
          <Field label="6-digit code">
            <input inputMode="numeric" autoComplete="one-time-code" value={code} onChange={(e) => setCode(e.target.value)} required />
          </Field>
        </>
      )}
      {step === "recovery" && (
        <>
          <div className="notice">Two-factor is on. Save these recovery codes somewhere safe (a password manager). Each works once if you lose your phone. They are not shown again.</div>
          <pre>{codes.join("\n")}</pre>
        </>
      )}
      <ErrorBox text={error} />
      <button type="submit" disabled={busy}>
        {step === "password" ? "Sign in" : step === "recovery" ? "I've saved them" : "Verify"}
      </button>
    </form>
  );
}

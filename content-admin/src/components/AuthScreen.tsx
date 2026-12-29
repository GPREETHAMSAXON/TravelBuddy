import { type FormEvent, useEffect, useState } from 'react';
import { ArrowUpRight, Sparkles } from 'lucide-react';
import QRCode from 'qrcode';
import { mfa, supabase } from '@/lib/supabase';
import { BrandMark } from '@/components/BrandMark';

type AuthMode = 'signin' | 'signup';
// After the password: the code from the authenticator app, or setting it up.
type MfaStep = null | 'code' | 'enrol' | 'recovery';

export function AuthScreen() {
  const [mode, setMode] = useState<AuthMode>('signin');
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [name, setName] = useState('');
  const [loading, setLoading] = useState(false);
  const [message, setMessage] = useState('');
  const [error, setError] = useState('');
  const [mfaStep, setMfaStep] = useState<MfaStep>(null);
  const [code, setCode] = useState('');
  const [setup, setSetup] = useState<{ secret: string; otpauthUrl: string } | null>(null);
  const [qr, setQr] = useState('');
  const [recoveryCodes, setRecoveryCodes] = useState<string[]>([]);

  useEffect(() => {
    if (setup) void QRCode.toDataURL(setup.otpauthUrl, { width: 200, margin: 1 }).then(setQr);
  }, [setup]);

  const handleSubmit = async (event: FormEvent<HTMLFormElement>): Promise<void> => {
    event.preventDefault();
    setLoading(true);
    setError('');
    setMessage('');

    if (mfaStep) {
      try {
        if (mfaStep === 'code') {
          await mfa.verify(code.trim());
          await mfa.finish();
        } else if (mfaStep === 'enrol') {
          const done = await mfa.confirm(code.trim());
          setRecoveryCodes(done.recoveryCodes);
          setMfaStep('recovery');
        } else {
          await mfa.finish();
        }
      } catch (err) {
        setError((err as Error).message);
      }
      setLoading(false);
      return;
    }

    if (!supabase) {
      setError('Sign-in is temporarily unavailable because the account service is not connected.');
      setLoading(false);
      return;
    }

    const result = mode === 'signin'
      ? await supabase.auth.signInWithPassword({ email, password })
      : await supabase.auth.signUp({ email, password, options: { data: { full_name: name } } });

    const mfaCode = (result.error as { code?: string } | null)?.code;
    if (mfaCode === 'mfa_code') {
      setMfaStep('code');
    } else if (mfaCode === 'mfa_enrol') {
      try {
        setSetup(await mfa.start());
        setMfaStep('enrol');
      } catch (err) {
        setError((err as Error).message);
      }
    } else if (result.error) {
      setError(result.error.message);
    } else if (mode === 'signup' && !result.data.session) {
      setMessage('Your account is ready. Check your inbox to confirm your email, then sign in.');
      setMode('signin');
    }
    setLoading(false);
  };

  return (
    <div className="min-h-screen bg-[#fbf8f4] px-5 py-8 text-[#1d1a17] sm:px-8 lg:px-12">
      <div className="mx-auto grid min-h-[calc(100vh-4rem)] max-w-[1320px] overflow-hidden rounded-[34px] border border-[#eadfd5] bg-white shadow-[0_30px_90px_rgba(68,42,17,0.12)] lg:grid-cols-[1.05fr_0.95fr]">
        <div className="relative hidden overflow-hidden bg-[#fff2df] p-12 lg:flex lg:flex-col lg:justify-between xl:p-16">
          <div className="absolute -right-16 -top-20 h-72 w-72 rounded-full border-[38px] border-[#f7a33c]/20" />
          <div className="absolute -bottom-32 -left-10 h-80 w-80 rounded-full bg-[#f5801a]/10 blur-2xl" />
          <BrandMark dark />
          <div className="relative max-w-[460px]">
            <p className="mb-5 text-xs font-bold uppercase tracking-[0.24em] text-[#db6c0b]">Explore India. Travel safely.</p>
            <h1 className="max-w-[440px] font-display text-6xl font-bold leading-[0.98] tracking-[-0.045em] text-[#231c17]">Every journey deserves a trusted companion.</h1>
            <p className="mt-7 max-w-[390px] text-base leading-7 text-[#786b60]">A calm command center for the people, places, and moments that make Travel Buddy special.</p>
          </div>
          <div className="relative flex items-center gap-3 text-sm font-medium text-[#826b58]"><Sparkles className="h-4 w-4 text-[#ef720e]" /> Good trips start with good people.</div>
        </div>
        <div className="flex items-center justify-center px-6 py-12 sm:px-12 lg:px-16 xl:px-24">
          <div className="w-full max-w-[390px]">
            <div className="mb-11 lg:hidden"><BrandMark dark /></div>
            <div className="mb-9">
              <p className="mb-3 text-xs font-bold uppercase tracking-[0.2em] text-[#ee720e]">Admin workspace</p>
              <h2 className="font-display text-4xl font-bold tracking-[-0.035em] text-[#251e19]">{mode === 'signin' ? 'Welcome back.' : 'Create your access.'}</h2>
              <p className="mt-3 text-sm leading-6 text-[#81766e]">{mode === 'signin' ? 'Sign in to see what is happening across Travel Buddy.' : 'Create an account, then ask an existing admin to give it access.'}</p>
            </div>
            {!supabase && <p className="mb-5 rounded-xl bg-[#fff5e8] px-4 py-3 text-sm font-medium leading-5 text-[#99601d]">Sign-in is not connected. Add VITE_SUPABASE_URL and VITE_SUPABASE_ANON_KEY to .env, then restart the app.</p>}
            <form className="space-y-5" onSubmit={handleSubmit}>
              {!mfaStep && mode === 'signup' && <Field label="Full name" value={name} onChange={setName} placeholder="Admin name" type="text" />}
              {!mfaStep && <Field label="Email address" value={email} onChange={setEmail} placeholder="you@travelbuddy.com" type="email" />}
              {!mfaStep && <Field label="Password" value={password} onChange={setPassword} placeholder="At least 6 characters" type="password" />}
              {mfaStep === 'enrol' && setup && (
                <div className="space-y-3 rounded-2xl border border-[#eadfd5] bg-[#fdfbf9] p-4 text-sm leading-6 text-[#665c54]">
                  <p>Admins sign in with a second step. Scan this with Google Authenticator (or any authenticator app), then enter the 6-digit code it shows.</p>
                  {qr && <img src={qr} alt="Authenticator QR code" className="mx-auto h-[200px] w-[200px]" />}
                  <p className="break-all text-xs">Or enter this key: <code className="font-mono">{setup.secret}</code></p>
                </div>
              )}
              {mfaStep === 'recovery' && (
                <div className="space-y-2 rounded-2xl border border-[#eadfd5] bg-[#fdfbf9] p-4 text-sm leading-6 text-[#665c54]">
                  <p className="font-semibold text-[#251e19]">Save these recovery codes somewhere safe.</p>
                  <p>Each one signs you in once if you lose your phone. They won&apos;t be shown again.</p>
                  <ul className="grid grid-cols-2 gap-1 font-mono text-xs">{recoveryCodes.map((c) => <li key={c}>{c}</li>)}</ul>
                </div>
              )}
              {(mfaStep === 'code' || mfaStep === 'enrol') && <Field label="Authenticator code" value={code} onChange={setCode} placeholder="123456" type="text" />}
              {error && <p className="rounded-xl bg-[#fff0ee] px-4 py-3 text-sm font-medium leading-5 text-[#b43e32]">{error}</p>}
              {message && <p className="rounded-xl bg-[#edf8ee] px-4 py-3 text-sm font-medium leading-5 text-[#35783d]">{message}</p>}
              <button disabled={loading} className="flex h-14 w-full items-center justify-center gap-2 rounded-2xl bg-[#f47712] text-sm font-bold text-white shadow-[0_12px_24px_rgba(244,119,18,0.22)] transition hover:bg-[#dd6509] disabled:cursor-not-allowed disabled:opacity-60" type="submit">
                {loading ? 'Please wait...' : mfaStep === 'recovery' ? 'I saved them: open the dashboard' : mfaStep ? 'Verify code' : mode === 'signin' ? 'Enter dashboard' : 'Create account'}
                {!loading && <ArrowUpRight className="h-4 w-4" />}
              </button>
            </form>
            <div className="mt-8 flex items-center justify-between border-t border-[#eee5dc] pt-6 text-sm">
              <span className="text-[#857970]">{mode === 'signin' ? 'New to Travel Buddy?' : 'Already have access?'}</span>
              <button className="font-bold text-[#dc6509] hover:text-[#b84f03]" onClick={() => { setMode(mode === 'signin' ? 'signup' : 'signin'); setError(''); setMessage(''); }} type="button">{mode === 'signin' ? 'Create account' : 'Sign in'}</button>
            </div>
          </div>
        </div>
      </div>
    </div>
  );
}

function Field({ label, value, onChange, placeholder, type }: { label: string; value: string; onChange: (value: string) => void; placeholder: string; type: string }) {
  return <label className="block"><span className="mb-2 block text-xs font-bold uppercase tracking-[0.13em] text-[#665c54]">{label}</span><input required value={value} onChange={(event) => onChange(event.target.value)} placeholder={placeholder} type={type} className="h-13 w-full rounded-2xl border border-[#e7ded6] bg-[#fdfbf9] px-4 text-sm text-[#221d19] outline-none transition placeholder:text-[#b4aaa1] focus:border-[#f28a32] focus:ring-4 focus:ring-[#f28a32]/10" /></label>;
}

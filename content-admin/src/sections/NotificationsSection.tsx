import { type ChangeEvent, useEffect, useRef, useState } from 'react';
import { BellRing, Copy, Eye, EyeOff, ImagePlus, Pencil, Send, Tag, Timer, Trash2, Users, X, XCircle } from 'lucide-react';
import {
  api,
  type Audience,
  type Campaign,
  type DestinationImage,
  type Engagement,
  errorMessage,
  type MealSlot,
  type NotificationButtonDef,
  type Offer,
  type Page,
} from '@/lib/adminApi';
import { formatDateTime } from '@/lib/adminData';
import { useAsync, useSubmit, useToast } from '@/lib/hooks';
import { sectionIntro } from '@/lib/sections';
import { ListSection, RowMain, RowSide } from '@/components/ListSection';
import {
  ActionModal,
  type ActionRequest,
  Avatar,
  Badge,
  cardClass,
  ErrorNote,
  FormField,
  FormModal,
  IconButton,
  inputClass,
  Loading,
  SectionHeader,
  SectionStat,
} from '@/components/ui';
import { fromLocalInput, type SectionProps, splitTags, toLocalInput } from './shared';

// ---- shared pieces -------------------------------------------------------------

const SLOTS: { key: MealSlot; label: string; emoji: string }[] = [
  { key: 'breakfast', label: 'Breakfast', emoji: '☕' },
  { key: 'lunch', label: 'Lunch', emoji: '🍛' },
  { key: 'snacks', label: 'Snacks', emoji: '🌅' },
  { key: 'dinner', label: 'Dinner', emoji: '🌙' },
];

/** Screens a notification can open in the app. */
const LINKS: { value: string; label: string }[] = [
  { value: '', label: 'Nothing (just open the app)' },
  { value: 'tb://explore', label: 'Explore map' },
  { value: 'tb://reels', label: 'Reels' },
  { value: 'tb://buddies', label: 'Find a buddy' },
  { value: 'tb://trips', label: 'My trips' },
  { value: 'tb://notifications', label: 'Notifications' },
  { value: 'custom', label: 'A web page (https://…)' },
];

const percent = (part: number, whole: number) => (whole ? `${Math.round((part / whole) * 100)}%` : '—');

/** One picture, uploaded when the form is saved. */
type OneImage = { path: string; url: string } | { file: File; url: string } | null;

function ImageField({ image, onChange, disabled, error }: { image: OneImage; onChange: (image: OneImage) => void; disabled: boolean; error?: string }) {
  const [problem, setProblem] = useState('');
  const preview = useRef<string | null>(null);
  useEffect(() => () => {
    if (preview.current) URL.revokeObjectURL(preview.current);
  }, []);
  const pick = (event: ChangeEvent<HTMLInputElement>) => {
    const file = event.target.files?.[0];
    event.target.value = '';
    if (!file) return;
    if (file.size > 5 * 1024 * 1024) {
      setProblem('Images can be up to 5 MB.');
      return;
    }
    setProblem('');
    if (preview.current) URL.revokeObjectURL(preview.current);
    preview.current = URL.createObjectURL(file);
    onChange({ file, url: preview.current });
  };
  return (
    <div className="sm:col-span-2">
      <p className="mb-1.5 text-xs font-bold text-[#665c54]">Picture</p>
      {image ? (
        <div className="relative w-fit">
          <img src={image.url} alt="" className="h-32 w-64 rounded-xl object-cover" />
          <button type="button" aria-label="Remove picture" disabled={disabled} onClick={() => onChange(null)} className="absolute right-1.5 top-1.5 rounded-full bg-white/90 p-1 text-[#5e554e] hover:text-[#b43e32]"><X className="h-3.5 w-3.5" /></button>
        </div>
      ) : (
        <label className="flex h-24 w-64 cursor-pointer flex-col items-center justify-center gap-1 rounded-xl border border-dashed border-[#e3cfbb] text-xs font-semibold text-[#8a7d72] hover:border-[#f39a4c]">
          <ImagePlus className="h-5 w-5 text-[#ef780d]" /> Add a picture (2:1 looks best)
          <input type="file" accept="image/jpeg,image/png,image/webp" disabled={disabled} className="sr-only" onChange={pick} />
        </label>
      )}
      {(problem || error) && <p className="mt-1 text-xs font-medium text-[#b43e32]">{problem || error}</p>}
    </div>
  );
}

async function uploadOne(image: OneImage, upload: (file: File) => Promise<DestinationImage>): Promise<string | null> {
  if (!image) return null;
  if ('file' in image) return (await upload(image.file)).path;
  return image.path;
}

function LinkField({ value, onChange, error, extra = [] }: { value: string; onChange: (value: string) => void; error?: string; extra?: { value: string; label: string }[] }) {
  const options = [...LINKS.slice(0, -1), ...extra, LINKS[LINKS.length - 1]];
  const known = options.some((o) => o.value === value && o.value !== 'custom');
  const [custom, setCustom] = useState(!known && value !== '');
  return (
    <FormField label="Opens" error={error} group hint="What tapping the notification opens in the app.">
      <div className="flex flex-col gap-2 sm:flex-row">
        <select className={inputClass} value={custom ? 'custom' : value} onChange={(event) => {
          if (event.target.value === 'custom') {
            setCustom(true);
            onChange('https://');
          } else {
            setCustom(false);
            onChange(event.target.value);
          }
        }}>
          {options.map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}
        </select>
        {custom && <input className={inputClass} value={value} maxLength={500} onChange={(event) => onChange(event.target.value)} placeholder="https://" />}
      </div>
    </FormField>
  );
}

/** How the notification looks on an Android phone. */
function PhonePreview({ title, body, image, buttons, channel }: { title: string; body: string; image: string | null; buttons: string[]; channel: string }) {
  return (
    <div className="rounded-[26px] bg-[#1f1b18] p-3 shadow-inner">
      <div className="rounded-2xl bg-white p-3.5 shadow">
        <div className="flex items-center gap-2 text-[11px] text-[#7a6f66]">
          <span className="flex h-5 w-5 items-center justify-center rounded-full bg-[#ff5e36] text-white"><BellRing className="h-3 w-3" /></span>
          <span className="font-semibold">Travel Buddy</span><span>·</span><span>{channel}</span><span>·</span><span>now</span>
        </div>
        <p className="mt-2 text-sm font-bold text-[#211a15]">{title || 'Title'}</p>
        <p className="mt-0.5 text-[13px] leading-5 text-[#5e554e]">{body || 'Your message'}</p>
        {image && <img src={image} alt="" className="mt-2.5 h-32 w-full rounded-xl object-cover" />}
        {buttons.length > 0 && (
          <div className="mt-2.5 flex gap-4 border-t border-[#f1e8e0] pt-2">
            {buttons.map((b) => <span key={b} className="text-[12px] font-bold uppercase tracking-wide text-[#ff5e36]">{b}</span>)}
          </div>
        )}
      </div>
    </div>
  );
}

// ---- campaigns -------------------------------------------------------------------

const STATUS_TONE: Record<Campaign['status'], string> = {
  draft: 'inactive',
  scheduled: 'pending',
  sending: 'pending',
  sent: 'completed',
  cancelled: 'suspended',
};

function AudienceFields({ audience, onChange }: { audience: Audience; onChange: (a: Audience) => void }) {
  const [count, setCount] = useState<number | null>(null);
  const [counting, setCounting] = useState(false);
  const [error, setError] = useState('');
  const toggle = <T extends string>(list: T[] | undefined, item: T) => {
    const set = new Set(list ?? []);
    if (set.has(item)) set.delete(item);
    else set.add(item);
    return set.size ? [...set] : undefined;
  };
  const days = (value: string) => {
    const n = Number(value);
    return value.trim() && Number.isFinite(n) && n > 0 ? Math.min(365, Math.round(n)) : undefined;
  };
  const check = async () => {
    setCounting(true);
    setError('');
    try {
      const r = await api.post<{ count: number }>('/campaigns/audience', { audience });
      setCount(r.count);
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setCounting(false);
    }
  };
  useEffect(() => setCount(null), [audience]);
  const chip = (on: boolean) => `rounded-full border px-3 py-1.5 text-xs font-bold transition ${on ? 'border-[#f47712] bg-[#fff0dd] text-[#c75d08]' : 'border-[#eadfd5] text-[#6e655d] hover:border-[#f39a4c]'}`;
  return (
    <div className="space-y-3 rounded-2xl border border-[#f0e4d8] bg-[#fffaf4] p-4 sm:col-span-2">
      <p className="text-xs font-bold text-[#665c54]">Who gets it <span className="font-medium text-[#94887e]">(leave everything empty for everyone with the app)</span></p>
      <div className="flex flex-wrap gap-2">
        {(['traveller', 'buddy'] as const).map((r) => (
          <button key={r} type="button" className={chip(Boolean(audience.roles?.includes(r)))} onClick={() => onChange({ ...audience, roles: toggle(audience.roles, r) })}>{r === 'traveller' ? 'Travellers' : 'Buddies'}</button>
        ))}
        <span className="mx-1 w-px bg-[#eadfd5]" />
        {([['en', 'English'], ['hi', 'Hindi'], ['te', 'Telugu']] as const).map(([code, name]) => (
          <button key={code} type="button" className={chip(Boolean(audience.locales?.includes(code)))} onClick={() => onChange({ ...audience, locales: toggle(audience.locales, code) })}>{name}</button>
        ))}
        <span className="mx-1 w-px bg-[#eadfd5]" />
        <button type="button" className={chip(Boolean(audience.hasWishlist))} onClick={() => onChange({ ...audience, hasWishlist: audience.hasWishlist ? undefined : true })}>Has saved places</button>
      </div>
      <div className="grid gap-3 sm:grid-cols-3">
        <FormField label="Interests (any)" hint="Separate with commas.">
          <input className={inputClass} value={audience.interests?.join(', ') ?? ''} onChange={(e) => onChange({ ...audience, interests: splitTags(e.target.value).length ? splitTags(e.target.value) : undefined })} placeholder="Beaches, Food" />
        </FormField>
        <FormField label="Joined in the last (days)">
          <input className={inputClass} type="number" min={1} max={365} value={audience.joinedWithinDays ?? ''} onChange={(e) => onChange({ ...audience, joinedWithinDays: days(e.target.value) })} />
        </FormField>
        <FormField label="No trip request for (days)">
          <input className={inputClass} type="number" min={1} max={365} value={audience.noTripForDays ?? ''} onChange={(e) => onChange({ ...audience, noTripForDays: days(e.target.value) })} />
        </FormField>
      </div>
      <div className="flex flex-wrap items-center gap-3">
        <button type="button" onClick={() => void check()} disabled={counting} className="flex items-center gap-2 rounded-xl border border-[#edd8c4] bg-white px-3 py-2 text-xs font-bold text-[#3e342b] hover:border-[#f39a4c] disabled:opacity-60"><Users className="h-4 w-4 text-[#e9700d]" /> {counting ? 'Counting…' : 'Count people'}</button>
        {count !== null && <span className="text-xs font-semibold text-[#5e554e]">{count.toLocaleString('en-IN')} {count === 1 ? 'person' : 'people'} with notifications on would get it.</span>}
        {error && <span className="text-xs font-medium text-[#b43e32]">{error}</span>}
      </div>
    </div>
  );
}

function CampaignForm({ campaign, onClose, onSaved }: { campaign: Campaign | null; onClose: () => void; onSaved: (c: Campaign) => void }) {
  const [form, setForm] = useState({
    title: campaign?.title ?? '',
    body: campaign?.body ?? '',
    category: campaign?.category ?? 'offers',
    link: campaign?.link ?? '',
    offer_id: campaign?.offer_id ?? '',
  });
  const [image, setImage] = useState<OneImage>(campaign?.image_path && campaign.image_url ? { path: campaign.image_path, url: campaign.image_url } : null);
  const [buttons, setButtons] = useState<NotificationButtonDef[]>(campaign?.actions ?? []);
  const [audience, setAudience] = useState<Audience>(campaign?.audience ?? {});
  const { saving, error, fields, submit } = useSubmit();
  const { data: offers } = useAsync('campaign-offers', () => api.get<Page<Offer>>('/offers', { pageSize: 50, active: 'true' }));

  const offerLinks = (offers?.rows ?? []).map((o) => ({ value: `tb://offers/${o.id}`, label: `Offer: ${o.title}` }));
  const setButton = (i: number, change: Partial<NotificationButtonDef>) => setButtons(buttons.map((b, j) => (j === i ? { ...b, ...change } : b)));
  const save = () => void submit(async () => {
    const image_path = await uploadOne(image, api.uploadCampaignImage);
    const body = {
      title: form.title,
      body: form.body,
      category: form.category,
      link: form.link || null,
      offer_id: form.offer_id || null,
      image_path,
      actions: buttons.filter((b) => b.title.trim()).map((b, i) => ({ id: b.id || `b${i + 1}`, title: b.title.trim(), ...(b.link ? { link: b.link } : {}) })),
      audience,
    };
    const saved = campaign ? await api.patch<Campaign>(`/campaigns/${campaign.id}`, body) : await api.post<Campaign>('/campaigns', body);
    onSaved(saved);
  });
  const missing = !form.title.trim() || !form.body.trim();

  return (
    <FormModal title={campaign ? 'Edit notification' : 'New notification'} submitLabel={campaign ? 'Save changes' : 'Save as draft'} saving={saving} error={error} disabled={missing} onSubmit={save} onClose={onClose}>
      <div className="grid gap-4 sm:grid-cols-2">
        <FormField label="Title" required wide error={fields.title} hint={`${form.title.length}/80. Emoji welcome: 🍛 🎉 🌅`}>
          <input className={inputClass} value={form.title} maxLength={80} onChange={(e) => setForm({ ...form, title: e.target.value })} placeholder="🎉 New year trips: 20% off" />
        </FormField>
        <FormField label="Message" required wide error={fields.body} hint={`${form.body.length}/240`}>
          <textarea className={inputClass} rows={3} value={form.body} maxLength={240} onChange={(e) => setForm({ ...form, body: e.target.value })} placeholder="Book a local buddy for New Year's Eve at RK Beach. Use code NY2027." />
        </FormField>
        <FormField label="Kind" error={fields.category} hint="Announcements also reach people who turned offers off.">
          <select className={inputClass} value={form.category} onChange={(e) => setForm({ ...form, category: e.target.value as Campaign['category'] })}>
            <option value="offers">Offer or idea</option>
            <option value="announcement">Announcement</option>
          </select>
        </FormField>
        <FormField label="Offer (optional)" error={fields.offer_id} hint="Counts results against an offer.">
          <select className={inputClass} value={form.offer_id} onChange={(e) => setForm({ ...form, offer_id: e.target.value })}>
            <option value="">None</option>
            {(offers?.rows ?? []).map((o) => <option key={o.id} value={o.id}>{o.title}</option>)}
          </select>
        </FormField>
        <div className="sm:col-span-2"><LinkField value={form.link} onChange={(link) => setForm({ ...form, link })} error={fields.link} extra={offerLinks} /></div>
        <ImageField image={image} onChange={setImage} disabled={saving} error={fields.image_path} />
        <div className="space-y-2 sm:col-span-2">
          <p className="text-xs font-bold text-[#665c54]">Buttons <span className="font-medium text-[#94887e]">(up to 3)</span></p>
          {buttons.map((b, i) => (
            <div key={i} className="flex flex-col gap-2 sm:flex-row">
              <input className={inputClass} value={b.title} maxLength={24} placeholder="Button label, e.g. Book now" onChange={(e) => setButton(i, { title: e.target.value })} />
              <select className={inputClass} value={b.id === 'later' ? 'later' : b.link ?? ''} onChange={(e) => {
                const v = e.target.value;
                if (v === 'later') setButton(i, { id: 'later', link: undefined, title: b.title || 'Remind me later' });
                else setButton(i, { id: b.id === 'later' ? `b${i + 1}` : b.id || `b${i + 1}`, link: v || undefined });
              }}>
                <option value="">Opens the app</option>
                {[...LINKS.slice(1, -1), ...offerLinks].map((o) => <option key={o.value} value={o.value}>Opens {o.label}</option>)}
                <option value="later">Reminds them in an hour</option>
              </select>
              <IconButton label="Remove button" icon={Trash2} danger onClick={() => setButtons(buttons.filter((_, j) => j !== i))} />
            </div>
          ))}
          {fields.actions && <p className="text-xs font-medium text-[#b43e32]">{fields.actions}</p>}
          {buttons.length < 3 && <button type="button" onClick={() => setButtons([...buttons, { id: `b${buttons.length + 1}`, title: '' }])} className="text-xs font-bold text-[#dc6509] underline underline-offset-2">Add a button</button>}
        </div>
        <AudienceFields audience={audience} onChange={setAudience} />
        {fields.audience && <p className="text-xs font-medium text-[#b43e32] sm:col-span-2">{fields.audience}</p>}
        <div className="sm:col-span-2">
          <p className="mb-1.5 text-xs font-bold text-[#665c54]">Preview</p>
          <PhonePreview title={form.title} body={form.body} image={image?.url ?? null} buttons={buttons.map((b) => b.title).filter(Boolean)} channel={form.category === 'announcement' ? 'News' : 'Offers and ideas'} />
        </div>
      </div>
    </FormModal>
  );
}

function ScheduleForm({ campaign, onClose, onDone }: { campaign: Campaign; onClose: () => void; onDone: (c: Campaign) => void }) {
  const [at, setAt] = useState(toLocalInput(campaign.send_at));
  const { saving, error, submit } = useSubmit();
  const save = () => void submit(async () => {
    onDone(await api.post<Campaign>(`/campaigns/${campaign.id}/schedule`, { send_at: fromLocalInput(at) }));
  });
  return (
    <FormModal title="Schedule" submitLabel="Schedule" saving={saving} error={error} disabled={!at} onSubmit={save} onClose={onClose}>
      <p className="text-sm text-[#5e554e]">“{campaign.title}” goes out at this time (your time zone). People in their quiet hours then don’t get it.</p>
      <FormField label="Send at" required><input className={inputClass} type="datetime-local" value={at} onChange={(e) => setAt(e.target.value)} /></FormField>
    </FormModal>
  );
}

export function CampaignsSection({ initialSearch }: SectionProps) {
  const [version, setVersion] = useState(0);
  const [form, setForm] = useState<{ campaign: Campaign | null } | null>(null);
  const [scheduling, setScheduling] = useState<Campaign | null>(null);
  const [action, setAction] = useState<ActionRequest | null>(null);
  const toast = useToast();
  const done = (message: string) => {
    setVersion((v) => v + 1);
    toast(message);
  };
  const editable = (c: Campaign) => c.status === 'draft' || c.status === 'scheduled';
  const test = async (c: Campaign) => {
    try {
      await api.post(`/campaigns/${c.id}/test`, {});
      toast('Sent to your phone. Sign in to the app with this admin account to see it.');
    } catch (e) {
      toast(`Not sent: ${errorMessage(e)}`);
    }
  };
  const sendNow = (c: Campaign) => setAction({
    title: 'Send now',
    message: `Send “${c.title}” to its audience now? People in their quiet hours, or who already got today's limit, are skipped.`,
    confirmLabel: 'Send now',
    run: async () => {
      await api.post(`/campaigns/${c.id}/schedule`, { send_at: null });
      done('Sending. Results show here as people open it.');
    },
  });
  const cancel = (c: Campaign) => setAction({
    title: 'Stop this notification',
    message: c.status === 'sending' ? 'Stop sending? People who already got it keep it.' : 'Cancel it? It won’t be sent.',
    confirmLabel: 'Stop',
    danger: true,
    run: async () => {
      await api.post(`/campaigns/${c.id}/cancel`, {});
      done('Stopped');
    },
  });
  const remove = (c: Campaign) => setAction({
    title: 'Delete notification',
    message: `Delete “${c.title}” and its results? Notifications already received stay on people's phones.`,
    confirmLabel: 'Delete',
    danger: true,
    run: async () => {
      await api.remove(`/campaigns/${c.id}`);
      done('Deleted');
    },
  });
  const duplicate = async (c: Campaign) => {
    try {
      await api.post('/campaigns', { title: c.title, body: c.body, category: c.category, link: c.link, actions: c.actions, audience: c.audience, offer_id: c.offer_id, image_path: c.image_path });
      done('Copied as a new draft');
    } catch (e) {
      toast(`Not copied: ${errorMessage(e)}`);
    }
  };

  return (
    <>
      <ListSection<Campaign>
        title="Campaigns" path="/campaigns" version={version} initialSearch={initialSearch} onRefresh={() => undefined}
        onAdd={() => setForm({ campaign: null })} addLabel="New notification" stats={[]}
        searchPlaceholder="Search by title or message"
        filters={[{ name: 'status', label: 'All statuses', options: (['draft', 'scheduled', 'sending', 'sent', 'cancelled'] as const).map((s) => ({ value: s, label: s[0].toUpperCase() + s.slice(1) })) }]}
        note="Bookings, payments, chat, SOS and trip reminders are sent by the app on their own. Use this for offers and news. Each person gets at most the daily limit set under Meal-time ideas, never in their quiet hours."
        emptyText="No notifications yet. Write the first one with New notification." rowKey={(row) => row.id}
        renderRow={(row) => {
          const s = row.stats ?? { sent: 0, opened: 0, tapped: 0 };
          const when = row.status === 'scheduled' ? `Sends ${formatDateTime(row.send_at)}` : row.sent_at ? `Sent ${formatDateTime(row.sent_at)}` : `Created ${formatDateTime(row.created_at)}`;
          return (
            <>
              <RowMain media={<Avatar url={row.image_url} icon={BellRing} />} title={row.title}
                lines={[row.body, `${when}${s.sent ? ` · ${s.sent.toLocaleString('en-IN')} sent · ${percent(s.opened, s.sent)} opened · ${percent(s.tapped, s.sent)} tapped a button` : ''}`]}
                onClick={editable(row) ? () => setForm({ campaign: row }) : undefined} />
              <RowSide>
                <Badge value={row.status} tone={STATUS_TONE[row.status]} />
                <IconButton label="Send a test to me" icon={BellRing} onClick={() => void test(row)} />
                {editable(row) && <IconButton label="Send now" icon={Send} onClick={() => sendNow(row)} />}
                {editable(row) && <IconButton label="Schedule" icon={Timer} onClick={() => setScheduling(row)} />}
                {editable(row) && <IconButton label="Edit" icon={Pencil} onClick={() => setForm({ campaign: row })} />}
                <IconButton label="Copy as new draft" icon={Copy} onClick={() => void duplicate(row)} />
                {(editable(row) || row.status === 'sending') && <IconButton label="Stop" icon={XCircle} danger onClick={() => cancel(row)} />}
                <IconButton label="Delete" icon={Trash2} danger onClick={() => remove(row)} />
              </RowSide>
            </>
          );
        }}
      />
      {form && <CampaignForm campaign={form.campaign} onClose={() => setForm(null)} onSaved={() => { setForm(null); done(form.campaign ? 'Saved' : 'Draft saved. Send a test, then send or schedule it.'); }} />}
      {scheduling && <ScheduleForm campaign={scheduling} onClose={() => setScheduling(null)} onDone={(c) => { setScheduling(null); done(`Scheduled for ${formatDateTime(c.send_at)}`); }} />}
      {action && <ActionModal action={action} onClose={() => setAction(null)} />}
    </>
  );
}

// ---- offers ------------------------------------------------------------------------

function OfferForm({ offer, onClose, onSaved }: { offer: Offer | null; onClose: () => void; onSaved: () => void }) {
  const [form, setForm] = useState({
    title: offer?.title ?? '',
    body: offer?.body ?? '',
    discount_label: offer?.discount_label ?? '',
    code: offer?.code ?? '',
    link: offer?.link ?? '',
    city: offer?.city ?? '',
    starts_at: toLocalInput(offer?.starts_at ?? null),
    ends_at: toLocalInput(offer?.ends_at ?? null),
  });
  const [slots, setSlots] = useState<MealSlot[]>(offer?.slots ?? []);
  const [active, setActive] = useState(offer?.is_active ?? true);
  const [image, setImage] = useState<OneImage>(offer?.image_path && offer.image_url ? { path: offer.image_path, url: offer.image_url } : null);
  const { saving, error, fields, submit } = useSubmit();
  const bind = (name: keyof typeof form) => ({
    className: inputClass,
    value: form[name],
    onChange: (event: { target: { value: string } }) => setForm({ ...form, [name]: event.target.value }),
  });
  const save = () => void submit(async () => {
    const image_path = await uploadOne(image, api.uploadOfferImage);
    const body = {
      title: form.title,
      body: form.body,
      discount_label: form.discount_label.trim() || null,
      code: form.code.trim().toUpperCase() || null,
      link: form.link || null,
      city: form.city.trim() || null,
      starts_at: fromLocalInput(form.starts_at),
      ends_at: fromLocalInput(form.ends_at),
      slots,
      is_active: active,
      image_path,
    };
    if (offer) await api.patch(`/offers/${offer.id}`, body);
    else await api.post('/offers', body);
    onSaved();
  });
  const missing = !form.title.trim() || !form.body.trim();
  const title = form.discount_label ? `☕ ${form.discount_label} · ${form.title}` : form.title;

  return (
    <FormModal title={offer ? 'Edit offer' : 'Add offer'} submitLabel={offer ? 'Save changes' : 'Add offer'} saving={saving} error={error} disabled={missing} onSubmit={save} onClose={onClose}>
      <div className="grid gap-4 sm:grid-cols-2">
        <FormField label="Title" required wide error={fields.title}><input {...bind('title')} maxLength={80} placeholder="Beach café breakfast" /></FormField>
        <FormField label="Message" required wide error={fields.body}><textarea {...bind('body')} rows={2} maxLength={240} placeholder="Free filter coffee with any breakfast at RK Beach." /></FormField>
        <FormField label="Discount label" error={fields.discount_label}><input {...bind('discount_label')} maxLength={24} placeholder="20% OFF" /></FormField>
        <FormField label="Code" error={fields.code} hint="Capital letters and digits."><input {...bind('code')} maxLength={20} placeholder="VIZAG20" /></FormField>
        <FormField label="Starts" error={fields.starts_at}><input {...bind('starts_at')} type="datetime-local" /></FormField>
        <FormField label="Ends" error={fields.ends_at}><input {...bind('ends_at')} type="datetime-local" /></FormField>
        <FormField label="City" error={fields.city} hint="Empty means every city."><input {...bind('city')} maxLength={120} placeholder="Visakhapatnam" /></FormField>
        <FormField label="Meal times" group error={fields.slots} hint="None ticked means any meal time.">
          <div className="flex flex-wrap gap-2">
            {SLOTS.map((s) => (
              <label key={s.key} className="flex items-center gap-1.5 text-sm font-semibold text-[#5e554e]">
                <input type="checkbox" className="h-4 w-4 accent-[#f47712]" checked={slots.includes(s.key)} onChange={(e) => setSlots(e.target.checked ? [...slots, s.key] : slots.filter((x) => x !== s.key))} /> {s.emoji} {s.label}
              </label>
            ))}
          </div>
        </FormField>
        <div className="sm:col-span-2"><LinkField value={form.link} onChange={(link) => setForm({ ...form, link })} error={fields.link} /></div>
        <ImageField image={image} onChange={setImage} disabled={saving} error={fields.image_path} />
        <label className="flex items-center gap-2 text-sm font-semibold text-[#5e554e] sm:col-span-2"><input type="checkbox" className="h-4 w-4 accent-[#f47712]" checked={active} onChange={(e) => setActive(e.target.checked)} /> Live (include in meal-time notifications)</label>
        <div className="sm:col-span-2">
          <p className="mb-1.5 text-xs font-bold text-[#665c54]">Preview</p>
          <PhonePreview title={title} body={form.code ? `${form.body} Use code ${form.code.toUpperCase()}.` : form.body} image={image?.url ?? null} buttons={['View offer', 'Remind me later']} channel="Offers and ideas" />
        </div>
      </div>
    </FormModal>
  );
}

export function OffersSection({ initialSearch }: SectionProps) {
  const [version, setVersion] = useState(0);
  const [form, setForm] = useState<{ offer: Offer | null } | null>(null);
  const [action, setAction] = useState<ActionRequest | null>(null);
  const toast = useToast();
  const done = (message: string) => {
    setVersion((v) => v + 1);
    toast(message);
  };
  const toggle = async (row: Offer) => {
    try {
      await api.patch(`/offers/${row.id}`, { is_active: !row.is_active });
      done(row.is_active ? 'Paused' : 'Live again');
    } catch (e) {
      toast(`Not saved: ${errorMessage(e)}`);
    }
  };
  const remove = (row: Offer) => setAction({
    title: 'Delete offer',
    message: `Delete “${row.title}”? Notifications already sent keep their text.`,
    confirmLabel: 'Delete',
    danger: true,
    run: async () => {
      await api.remove(`/offers/${row.id}`);
      done('Offer deleted');
    },
  });
  const activeWindow = (o: Offer) => [o.starts_at && `from ${formatDateTime(o.starts_at)}`, o.ends_at && `until ${formatDateTime(o.ends_at)}`].filter(Boolean).join(' ') || 'No end date';

  return (
    <>
      <ListSection<Offer>
        title="Offers" path="/offers" version={version} initialSearch={initialSearch} onRefresh={() => undefined}
        onAdd={() => setForm({ offer: null })} addLabel="Add offer" stats={[]}
        searchPlaceholder="Search by title, code or city"
        filters={[{ name: 'active', label: 'All offers', options: [{ value: 'true', label: 'Live' }, { value: 'false', label: 'Paused' }] }]}
        note="Each meal-time notification shows one live offer for that meal, picked per person, so different people see different offers. With no live offer, people get a place from their wishlist or a featured destination."
        emptyText="No offers yet. Add one with Add offer." rowKey={(row) => row.id}
        renderRow={(row) => (
          <>
            <RowMain media={<Avatar url={row.image_url} icon={Tag} />} title={row.discount_label ? `${row.discount_label} · ${row.title}` : row.title}
              lines={[row.body, [row.code && `Code ${row.code}`, row.slots.length ? row.slots.join(', ') : 'Any meal time', row.city ?? 'All cities', activeWindow(row)].filter(Boolean).join(' · ')]}
              onClick={() => setForm({ offer: row })} />
            <RowSide>
              <Badge value={row.is_active ? 'Live' : 'Paused'} tone={row.is_active ? 'active' : 'inactive'} />
              <IconButton label={row.is_active ? 'Pause' : 'Make live'} icon={row.is_active ? EyeOff : Eye} onClick={() => void toggle(row)} />
              <IconButton label="Edit" icon={Pencil} onClick={() => setForm({ offer: row })} />
              <IconButton label="Delete" icon={Trash2} danger onClick={() => remove(row)} />
            </RowSide>
          </>
        )}
      />
      {form && <OfferForm offer={form.offer} onClose={() => setForm(null)} onSaved={() => { setForm(null); done(form.offer ? 'Offer saved' : 'Offer added'); }} />}
      {action && <ActionModal action={action} onClose={() => setAction(null)} />}
    </>
  );
}

// ---- meal-time ideas -----------------------------------------------------------------

const EXAMPLES: Record<MealSlot, { title: string; body: string }> = {
  breakfast: { title: '☕ Good morning, Saxon', body: 'Start the day at Kailasagiri, before the crowds. A local buddy can take you there.' },
  lunch: { title: '🍛 Lunch break, Saxon?', body: 'Pair lunch with a quick trip to RK Beach. Buddies nearby are free this afternoon.' },
  snacks: { title: '🌅 Snack-time escape, Saxon', body: "Golden hour at Rushikonda starts soon. Grab a snack and go." },
  dinner: { title: '🌙 Plans for tonight, Saxon?', body: "Dinner near Yarada Beach? See what's on and book a buddy for tomorrow." },
};

export function MealIdeasSection() {
  const { data, loading, error, reload } = useAsync('engagement', () => api.get<Engagement>('/engagement'));
  const [draft, setDraft] = useState<Engagement | null>(null);
  const { saving, error: saveError, submit } = useSubmit();
  const toast = useToast();
  useEffect(() => {
    if (data) setDraft(data);
  }, [data]);
  const intro = sectionIntro['Meal-time ideas'];
  const kind = (k: string) => data?.today.find((t) => t.kind === k) ?? { sent: 0, opened: 0, tapped: 0 };
  const save = () => void submit(async () => {
    if (!draft) return;
    await api.patch('/engagement', { meal_ideas: draft.meal_ideas, daily_cap: draft.daily_cap, slots: draft.slots });
    toast('Saved');
    void reload();
  });
  const meal = kind('meal');
  const campaigns = kind('campaign');
  const reminders = kind('reminder');

  return (
    <div>
      <SectionHeader title="Meal-time ideas" {...intro} loading={loading} onRefresh={() => void reload()} />
      {error && <ErrorNote message={error} onRetry={() => void reload()} />}
      {!draft ? (!error && <Loading />) : (
        <>
          <div className="grid gap-4 md:grid-cols-3">
            <SectionStat value={data?.users_with_phones} label="People with the app's notifications" note="Signed in on a phone with notifications allowed" />
            <SectionStat value={meal.sent} label="Meal-time ideas sent today" note={`${percent(meal.opened, meal.sent)} opened · ${percent(meal.tapped, meal.sent)} tapped a button`} />
            <SectionStat value={campaigns.sent + reminders.sent} label="Campaigns and reminders today" note={`${campaigns.sent} campaigns · ${reminders.sent} trip reminders`} />
          </div>
          <div className={`mt-5 grid gap-6 p-5 sm:p-6 lg:grid-cols-[1fr_360px] ${cardClass}`}>
            <div className="space-y-5">
              <label className="flex items-center gap-3 text-sm font-bold text-[#3e342b]">
                <input type="checkbox" className="h-5 w-5 accent-[#f47712]" checked={draft.meal_ideas} onChange={(e) => setDraft({ ...draft, meal_ideas: e.target.checked })} />
                Send meal-time ideas to travellers
              </label>
              <div className="grid gap-4 sm:grid-cols-4">
                {SLOTS.map((s) => (
                  <FormField key={s.key} label={`${s.emoji} ${s.label}`} hint="India time">
                    <input className={inputClass} type="time" value={draft.slots[s.key] ?? ''} onChange={(e) => setDraft({ ...draft, slots: { ...draft.slots, [s.key]: e.target.value } })} />
                  </FormField>
                ))}
              </div>
              <FormField label="Most offers and ideas per person per day" hint="Campaigns count too. Bookings, payments, chat and SOS are never limited.">
                <select className={`${inputClass} sm:w-40`} value={draft.daily_cap} onChange={(e) => setDraft({ ...draft, daily_cap: Number(e.target.value) })}>
                  {[0, 1, 2, 3, 4, 5, 6].map((n) => <option key={n} value={n}>{n === 0 ? 'None' : n}</option>)}
                </select>
              </FormField>
              <p className="rounded-xl border border-[#f2dec6] bg-[#fff7ec] px-4 py-3 text-xs font-medium leading-5 text-[#8a5d29]">
                Each traveller gets one idea per meal time, in their language, unless they turned meal-time ideas off, are in their quiet hours (10 pm to 8 am unless they changed it) or already reached the daily limit.
                {data ? ` ${data.opted_out.toLocaleString('en-IN')} people turned offers or ideas off.` : ''}
              </p>
              {saveError && <ErrorNote message={saveError} />}
              <button type="button" disabled={saving} onClick={save} className="rounded-xl bg-[#f47712] px-4 py-3 text-sm font-bold text-white hover:bg-[#db650b] disabled:opacity-60">{saving ? 'Saving…' : 'Save'}</button>
            </div>
            <div className="space-y-3">
              <p className="text-xs font-bold text-[#665c54]">What travellers see (without a live offer)</p>
              {SLOTS.map((s) => <PhonePreview key={s.key} title={EXAMPLES[s.key].title} body={EXAMPLES[s.key].body} image={null} buttons={['Explore', 'Find a buddy']} channel={`${s.label}, ${draft.slots[s.key] ?? ''}`} />)}
            </div>
          </div>
        </>
      )}
    </div>
  );
}

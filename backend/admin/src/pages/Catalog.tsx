import { useEffect, useState } from "react";
import { api, rupees, type Schemas } from "../api/client";
import { Badge, Empty, ErrorBox, Field, Page, useAction, useLoad } from "../ui";

type City = Schemas["AdminCity"];
type Translations = Schemas["Translations"];
type Lang = "hi" | "te";

const LANGS: { code: Lang; name: string }[] = [
  { code: "hi", name: "Hindi" },
  { code: "te", name: "Telugu" },
];
const PLACE_TEXT = ["name", "tagline", "shortDescription", "description", "address", "priceNote", "featuredTag"] as const;
const EXP_TEXT = ["title", "summary", "description"] as const;
const LONG = new Set(["description", "shortDescription", "summary"]);

export function Catalog() {
  const cities = useLoad(() => api().GET("/v1/admin/cities"), []);
  const [slug, setSlug] = useState<string>("");
  const city = cities.data?.items.find((c) => c.slug === slug);
  useEffect(() => {
    if (!slug && cities.data?.items.length) setSlug(cities.data.items[0].slug);
  }, [cities.data, slug]);
  return (
    <Page title="Cities and places">
      <ErrorBox text={cities.error} />
      <table>
        <thead>
          <tr>
            <th>City</th>
            <th>Live</th>
            <th>Places</th>
            <th>Trips</th>
            <th>Verified buddies</th>
            <th>Fare rates</th>
            <th>Still needed</th>
          </tr>
        </thead>
        <tbody>
          {cities.data?.items.map((c) => (
            <tr key={c.slug} className={`clickable ${c.slug === slug ? "selected" : ""}`} onClick={() => setSlug(c.slug)}>
              <td>
                <strong>{c.name}</strong> <span className="muted">{c.state}</span>
              </td>
              <td>{c.isActive ? <Badge tone="ok">live</Badge> : <Badge>hidden</Badge>}</td>
              <td>{c.publishedPlaces}</td>
              <td>{c.publishedExperiences}</td>
              <td>{c.verifiedBuddies}</td>
              <td>{c.fareRates}</td>
              <td className="muted">{c.missing.join("; ") || "—"}</td>
            </tr>
          ))}
        </tbody>
      </table>
      <p className="muted">
        To add a whole city, write a city pack (see <code>api/cities/README.md</code>) and run <code>admin import-city</code>. New places
        and trips come in through packs; this page edits what is there and switches cities on.
      </p>
      {city && <CityEditor key={city.slug + city.isActive} city={city} onSaved={() => void cities.reload()} />}
      {city && <Places city={city.slug} />}
      {city && <Experiences city={city.slug} />}
    </Page>
  );
}

function TranslationFields({ fields, value, onChange }: { fields: readonly string[]; value: Translations; onChange: (t: Translations) => void }) {
  const set = (lang: Lang, field: string, text: string) => {
    const next: Translations = { ...value, [lang]: { ...(value[lang] ?? {}) } };
    if (text.trim()) next[lang]![field] = text;
    else delete next[lang]![field];
    onChange(next);
  };
  return (
    <div className="grid2">
      {LANGS.map((l) => (
        <fieldset key={l.code}>
          <legend>{l.name}</legend>
          {fields.map((f) => (
            <Field key={f} label={f}>
              {LONG.has(f) ? (
                <textarea lang={l.code} value={value[l.code]?.[f] ?? ""} onChange={(e) => set(l.code, f, e.target.value)} />
              ) : (
                <input lang={l.code} value={value[l.code]?.[f] ?? ""} onChange={(e) => set(l.code, f, e.target.value)} />
              )}
            </Field>
          ))}
        </fieldset>
      ))}
      <p className="muted">Empty boxes fall back to English.</p>
    </div>
  );
}

function CityEditor({ city, onSaved }: { city: City; onSaved: () => void }) {
  const [emergency, setEmergency] = useState(city.emergencyNumber ?? "112");
  const [police, setPolice] = useState(city.policeControlRoom ?? "");
  const [tr, setTr] = useState<Translations>(city.translations ?? {});
  const act = useAction();
  const patch = (body: Schemas["CityInput"]) =>
    act.run(() => api().PATCH("/v1/admin/cities/{citySlug}", { params: { path: { citySlug: city.slug } }, body }));
  const save = async () => {
    if (await patch({ emergencyNumber: emergency, policeControlRoom: police, translations: tr })) onSaved();
  };
  const toggle = async () => {
    const on = !city.isActive;
    if (!confirm(on ? `Make ${city.name} visible to everyone in the app?` : `Hide ${city.name} from the app? Existing bookings stay.`)) return;
    if (await patch({ isActive: on })) onSaved();
  };
  return (
    <div className="panel">
      <h2>
        {city.name} <code>{city.slug}</code>
      </h2>
      <div className="row">
        <button className={city.isActive ? "danger" : ""} disabled={act.busy || (!city.isActive && city.missing.length > 0)} onClick={toggle}>
          {city.isActive ? "Hide this city" : "Make this city live"}
        </button>
        {!city.isActive && city.missing.length > 0 && <span className="muted">Needs: {city.missing.join("; ")}</span>}
      </div>
      <div className="grid2">
        <Field label="Emergency number (SOS screen)">
          <input value={emergency} onChange={(e) => setEmergency(e.target.value)} />
        </Field>
        <Field label="Police control room">
          <input value={police} onChange={(e) => setPolice(e.target.value)} />
        </Field>
      </div>
      <TranslationFields fields={["name", "state"]} value={tr} onChange={setTr} />
      <ErrorBox text={act.error} />
      <button disabled={act.busy} onClick={save}>Save city</button>
    </div>
  );
}

function Places({ city }: { city: string }) {
  const list = useLoad(() => api().GET("/v1/admin/places", { params: { query: { city } } }), [city]);
  const [open, setOpen] = useState<string | null>(null);
  return (
    <div className="panel">
      <h2>Places</h2>
      <ErrorBox text={list.error} />
      {list.data?.items.length === 0 && <Empty>No places yet.</Empty>}
      <table>
        <tbody>
          {list.data?.items.map((p) => (
            <tr key={p.id} className={`clickable ${open === p.id ? "selected" : ""}`} onClick={() => setOpen(open === p.id ? null : p.id)}>
              <td>
                <strong>{p.name}</strong> <span className="muted">{p.category.name}</span>
              </td>
              <td>{p.isPublished ? <Badge tone="ok">published</Badge> : <Badge>draft</Badge>}</td>
              <td>{p.priceFrom ? rupees(p.priceFrom.amountMinor) : "free"}</td>
            </tr>
          ))}
        </tbody>
      </table>
      {open && <PlaceEditor key={open} id={open} onSaved={() => void list.reload()} />}
    </div>
  );
}

function PlaceEditor({ id, onSaved }: { id: string; onSaved: () => void }) {
  const d = useLoad(() => api().GET("/v1/admin/places/{placeId}", { params: { path: { placeId: id } } }), [id]);
  const [form, setForm] = useState<Record<string, string>>({});
  const [published, setPublished] = useState(false);
  const [tr, setTr] = useState<Translations>({});
  const act = useAction();
  useEffect(() => {
    if (!d.data) return;
    const p = d.data;
    setForm(Object.fromEntries(PLACE_TEXT.map((f) => [f, String(p[f] ?? "")])));
    setPublished(p.isPublished);
    setTr(p.translations ?? {});
  }, [d.data]);
  if (!d.data) return <ErrorBox text={d.error} />;
  const save = async () => {
    const ok = await act.run(() =>
      api().PATCH("/v1/admin/places/{placeId}", {
        params: { path: { placeId: id } },
        body: { ...form, isPublished: published, translations: tr },
      }),
    );
    if (ok) onSaved();
  };
  return (
    <div className="editor">
      {PLACE_TEXT.map((f) => (
        <Field key={f} label={f}>
          {LONG.has(f) ? (
            <textarea value={form[f] ?? ""} onChange={(e) => setForm({ ...form, [f]: e.target.value })} />
          ) : (
            <input value={form[f] ?? ""} onChange={(e) => setForm({ ...form, [f]: e.target.value })} />
          )}
        </Field>
      ))}
      <label className="check">
        <input type="checkbox" checked={published} onChange={(e) => setPublished(e.target.checked)} /> Published
      </label>
      <h3>Translations</h3>
      <TranslationFields fields={PLACE_TEXT} value={tr} onChange={setTr} />
      <ErrorBox text={act.error} />
      <button disabled={act.busy} onClick={save}>Save place</button>
    </div>
  );
}

function Experiences({ city }: { city: string }) {
  const list = useLoad(() => api().GET("/v1/admin/experiences", { params: { query: { city } } }), [city]);
  const [open, setOpen] = useState<string | null>(null);
  return (
    <div className="panel">
      <h2>Trips</h2>
      <ErrorBox text={list.error} />
      {list.data?.items.length === 0 && <Empty>No trips yet.</Empty>}
      <table>
        <tbody>
          {list.data?.items.map((x) => (
            <tr key={x.id} className={`clickable ${open === x.id ? "selected" : ""}`} onClick={() => setOpen(open === x.id ? null : x.id)}>
              <td>
                <strong>{x.title}</strong> <span className="muted">{x.durationDays} day(s)</span>
              </td>
              <td>{x.isPublished ? <Badge tone="ok">published</Badge> : <Badge>draft</Badge>}</td>
              <td>{rupees(x.priceFrom.amountMinor)}</td>
            </tr>
          ))}
        </tbody>
      </table>
      {open && <ExperienceEditor key={open} id={open} onSaved={() => void list.reload()} />}
    </div>
  );
}

function ExperienceEditor({ id, onSaved }: { id: string; onSaved: () => void }) {
  const d = useLoad(() => api().GET("/v1/admin/experiences/{experienceId}", { params: { path: { experienceId: id } } }), [id]);
  const [form, setForm] = useState<Record<string, string>>({});
  const [published, setPublished] = useState(false);
  const [tr, setTr] = useState<Translations>({});
  const act = useAction();
  useEffect(() => {
    if (!d.data) return;
    const x = d.data;
    setForm(Object.fromEntries(EXP_TEXT.map((f) => [f, String(x[f] ?? "")])));
    setPublished(x.isPublished);
    setTr(x.translations ?? {});
  }, [d.data]);
  if (!d.data) return <ErrorBox text={d.error} />;
  const save = async () => {
    const ok = await act.run(() =>
      api().PATCH("/v1/admin/experiences/{experienceId}", {
        params: { path: { experienceId: id } },
        body: { ...form, isPublished: published, translations: tr },
      }),
    );
    if (ok) onSaved();
  };
  return (
    <div className="editor">
      {EXP_TEXT.map((f) => (
        <Field key={f} label={f}>
          {LONG.has(f) ? (
            <textarea value={form[f] ?? ""} onChange={(e) => setForm({ ...form, [f]: e.target.value })} />
          ) : (
            <input value={form[f] ?? ""} onChange={(e) => setForm({ ...form, [f]: e.target.value })} />
          )}
        </Field>
      ))}
      <p className="muted">Stops: {d.data.stops?.map((s) => s.name).join(" → ") || "none"}</p>
      <label className="check">
        <input type="checkbox" checked={published} onChange={(e) => setPublished(e.target.checked)} /> Published
      </label>
      <h3>Translations</h3>
      <TranslationFields fields={EXP_TEXT} value={tr} onChange={setTr} />
      <ErrorBox text={act.error} />
      <button disabled={act.busy} onClick={save}>Save trip</button>
    </div>
  );
}

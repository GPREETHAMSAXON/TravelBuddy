import { useEffect, useRef, useState } from "react";
import { api, fmtTime, type Schemas } from "../api/client";
import { Badge, Empty, ErrorBox, Field, Page, useAction, useLoad } from "../ui";

type Incident = Schemas["OpsIncident"];

function age(iso: string) {
  const s = Math.round((Date.now() - new Date(iso).getTime()) / 1000);
  return s < 90 ? `${s}s ago` : s < 5400 ? `${Math.round(s / 60)} min ago` : fmtTime(iso);
}

function mapsLink(f: { lat: number; lng: number }) {
  return `https://www.google.com/maps?q=${f.lat},${f.lng}`;
}

/**
 * The SOS desk. Open incidents refresh every 5 seconds; a new one plays a
 * sound and raises a browser notification. Follow docs/runbooks/sos.md.
 */
export function Sos({ onOpenCount }: { onOpenCount: (n: number) => void }) {
  const [status, setStatus] = useState<"open" | "resolved" | "all">("open");
  const [selected, setSelected] = useState("");
  const list = useLoad(() => api().GET("/v1/admin/sos", { params: { query: { status } } }), [status]);
  const seen = useRef<Set<string> | null>(null);

  useEffect(() => {
    const t = setInterval(() => void list.reload(), 5000);
    return () => clearInterval(t);
  }, [list.reload]);

  useEffect(() => {
    const items = list.data?.items ?? [];
    const open = items.filter((i) => i.status === "open");
    if (status === "open") onOpenCount(open.length);
    const ids = new Set(open.map((i) => i.id));
    if (seen.current) {
      const fresh = open.filter((i) => !seen.current!.has(i.id));
      if (fresh.length) alarm(fresh[0]);
    }
    seen.current = ids;
  }, [list.data, status, onOpenCount]);

  const unacked = (list.data?.items ?? []).filter((i) => i.status === "open" && !i.acknowledgedAt);
  return (
    <Page
      title="SOS desk"
      actions={
        <>
          <button className="secondary" onClick={() => void Notification.requestPermission()}>Enable alerts</button>
          <select value={status} onChange={(e) => setStatus(e.target.value as typeof status)}>
            <option value="open">Open</option>
            <option value="resolved">Resolved</option>
            <option value="all">All</option>
          </select>
        </>
      }
    >
      {unacked.length > 0 && <div className="alarm">{unacked.length} SOS not acknowledged. Acknowledge now, then call the person.</div>}
      <ErrorBox text={list.error} />
      <div className="split">
        <div>
          {list.data?.items.length === 0 && <Empty>No incidents.</Empty>}
          <table>
            <tbody>
              {list.data?.items.map((i) => (
                <IncidentRow key={i.id} i={i} selected={selected === i.id} onClick={() => setSelected(i.id)} />
              ))}
            </tbody>
          </table>
        </div>
        <div>{selected ? <IncidentDetail id={selected} onChanged={() => void list.reload()} /> : <Empty>Pick an incident.</Empty>}</div>
      </div>
    </Page>
  );
}

function IncidentRow({ i, selected, onClick }: { i: Incident; selected: boolean; onClick: () => void }) {
  return (
    <tr className={`clickable ${selected ? "selected" : ""}`} onClick={onClick}>
      <td>
        <strong>{i.user.displayName}</strong> <span className="muted">{i.user.phone}</span>
        <div className="muted">opened {age(i.openedAt)}</div>
        {i.status === "open" && !i.acknowledgedAt && <Badge tone="bad">Not acknowledged</Badge>}
        {i.signalLost && <Badge tone="bad">Signal lost</Badge>}
        {i.alertsFailed > 0 && <Badge tone="bad">{i.alertsFailed} alert(s) failed</Badge>}
        {i.escalatedAt && <Badge tone="warn">Escalated</Badge>}
        {i.calledEmergency && <Badge tone="info">Called 112</Badge>}
        {i.bookingId && <Badge>On a trip</Badge>}
        {i.status === "resolved" && <Badge tone="ok">{i.outcome}</Badge>}
      </td>
    </tr>
  );
}

function IncidentDetail({ id, onChanged }: { id: string; onChanged: () => void }) {
  const d = useLoad(() => api().GET("/v1/admin/sos/{id}", { params: { path: { id } } }), [id]);
  const act = useAction();
  const [note, setNote] = useState("");
  const [outcome, setOutcome] = useState<"safe" | "false_alarm" | "handled">("safe");

  useEffect(() => {
    const t = setInterval(() => void d.reload(), 10000);
    return () => clearInterval(t);
  }, [d.reload]);

  const done = async (ok: boolean) => {
    if (ok) {
      setNote("");
      await d.reload();
      onChanged();
    }
  };
  if (d.error) return <ErrorBox text={d.error} />;
  const x = d.data;
  if (!x) return <Empty>Loading…</Empty>;
  return (
    <div className="panel">
      <h2>
        {x.user.displayName} <a href={`tel:${x.user.phone ?? ""}`}>{x.user.phone}</a>
      </h2>
      <dl className="kv">
        <dt>Opened</dt>
        <dd>{fmtTime(x.openedAt)}</dd>
        <dt>Last location</dt>
        <dd>
          {x.lastLocation ? (
            <>
              <a href={mapsLink(x.lastLocation)} target="_blank" rel="noreferrer">
                {x.lastLocation.lat.toFixed(5)}, {x.lastLocation.lng.toFixed(5)}
              </a>{" "}
              ±{x.lastLocation.accuracyM ?? "?"} m, {age(x.lastLocation.at)}
              {x.signalLost && <Badge tone="bad">Signal lost</Badge>}
            </>
          ) : (
            "none yet"
          )}
        </dd>
        <dt>Tracking link</dt>
        <dd>
          <a href={x.trackingUrl} target="_blank" rel="noreferrer">open</a> (share only with police and the person's contacts)
        </dd>
        {x.note && (
          <>
            <dt>Their note</dt>
            <dd>{x.note}</dd>
          </>
        )}
        {x.booking && (
          <>
            <dt>Trip</dt>
            <dd>
              {x.booking.reference} ({x.booking.status}) {fmtTime(x.booking.start)}
              <br />
              traveller {x.booking.traveller.displayName} {x.booking.traveller.phone}
              <br />
              buddy {x.booking.buddy.displayName} {x.booking.buddy.phone}
              <div className="muted">Don't contact the other person before the police are involved.</div>
            </dd>
          </>
        )}
      </dl>
      <Trail fixes={x.trail} />
      <h2>Alerts to contacts</h2>
      <table>
        <tbody>
          {x.alerts.map((a, i) => (
            <tr key={i}>
              <td>{a.name}</td>
              <td>
                <a href={`tel:${a.phone}`}>{a.phone}</a>
              </td>
              <td>
                {a.channel} {a.kind}
              </td>
              <td>
                <Badge tone={a.status === "sent" ? "ok" : a.status === "failed" ? "bad" : "warn"}>{a.status}</Badge>
                {a.status === "failed" && <div className="muted">Call this contact yourself.</div>}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {x.status === "open" && (
        <>
          <h2>Actions</h2>
          {!x.acknowledgedAt && (
            <button disabled={act.busy} onClick={async () => done(await act.run(() => api().POST("/v1/admin/sos/{id}/acknowledge", { params: { path: { id } } })))}>
              Acknowledge
            </button>
          )}
          <Field label="Note (who you called, police reference, what you heard)">
            <textarea value={note} onChange={(e) => setNote(e.target.value)} maxLength={1000} />
          </Field>
          <div className="grid2">
            <button
              className="danger"
              disabled={act.busy || note.trim().length < 5}
              onClick={async () => done(await act.run(() => api().POST("/v1/admin/sos/{id}/escalate", { params: { path: { id } }, body: { note } })))}
            >
              Record escalation to police
            </button>
            <div className="actions">
              <select value={outcome} onChange={(e) => setOutcome(e.target.value as typeof outcome)}>
                <option value="safe">Safe</option>
                <option value="handled">Handled (police took over)</option>
                <option value="false_alarm">False alarm</option>
              </select>
              <button
                className="secondary"
                disabled={act.busy || note.trim().length < 5}
                onClick={async () => {
                  if (!confirm("Close this incident? Contacts get an all-clear SMS.")) return;
                  await done(await act.run(() => api().POST("/v1/admin/sos/{id}/resolve", { params: { path: { id } }, body: { outcome, note } })));
                }}
              >
                Resolve
              </button>
            </div>
          </div>
          <ErrorBox text={act.error} />
        </>
      )}
      {x.escalationNote && <p><strong>Escalation:</strong> {x.escalationNote}</p>}
      {x.resolutionNote && <p><strong>Resolution:</strong> {x.resolutionNote}</p>}
    </div>
  );
}

/** The last hour's positions as a small plot, newest dot largest. */
function Trail({ fixes }: { fixes: Schemas["StoredFix"][] }) {
  if (fixes.length < 2) return null;
  const lats = fixes.map((f) => f.lat);
  const lngs = fixes.map((f) => f.lng);
  const [minLat, maxLat, minLng, maxLng] = [Math.min(...lats), Math.max(...lats), Math.min(...lngs), Math.max(...lngs)];
  const span = Math.max(maxLat - minLat, maxLng - minLng, 0.0005);
  const W = 360;
  const x = (lng: number) => 10 + ((lng - minLng) / span) * (W - 20);
  const y = (lat: number) => W - 10 - ((lat - minLat) / span) * (W - 20);
  const pts = [...fixes].reverse();
  const metres = Math.round(span * 111000);
  return (
    <>
      <h2>Movement, last hour</h2>
      <svg className="trail" width={W} height={W} viewBox={`0 0 ${W} ${W}`} role="img" aria-label="Location trail">
        <polyline fill="none" stroke="#0969da" strokeWidth="2" points={pts.map((f) => `${x(f.lng)},${y(f.lat)}`).join(" ")} />
        {pts.map((f, i) => (
          <circle key={i} cx={x(f.lng)} cy={y(f.lat)} r={i === pts.length - 1 ? 6 : 2.5} fill={i === pts.length - 1 ? "#cf222e" : "#0969da"} />
        ))}
        <text x={10} y={16} fontSize="11" fill="#5f6670">north up · box ≈ {metres} m wide</text>
      </svg>
    </>
  );
}

function alarm(i: Incident) {
  try {
    const ctx = new AudioContext();
    const o = ctx.createOscillator();
    o.frequency.value = 880;
    o.connect(ctx.destination);
    o.start();
    o.stop(ctx.currentTime + 0.6);
  } catch {
    /* no audio */
  }
  if ("Notification" in window && Notification.permission === "granted") {
    new Notification(`SOS: ${i.user.displayName}`, { body: "Acknowledge and call now.", requireInteraction: true });
  }
}

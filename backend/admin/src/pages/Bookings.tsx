import { useState } from "react";
import { api, fmtTime, rupees, type Schemas } from "../api/client";
import { Badge, Empty, ErrorBox, Field, Page, useAction, useLoad } from "../ui";

type Filter = "disputed" | "requested" | "active" | "all";

export function Bookings() {
  const [status, setStatus] = useState<Filter>("disputed");
  const [cursor, setCursor] = useState<string | undefined>();
  const [open, setOpen] = useState<Schemas["Booking"] | null>(null);
  const list = useLoad(() => api().GET("/v1/admin/bookings", { params: { query: { status, cursor, limit: 50 } } }), [status, cursor]);
  return (
    <Page
      title="Bookings"
      actions={
        <select value={status} onChange={(e) => { setStatus(e.target.value as Filter); setCursor(undefined); }}>
          <option value="disputed">Problems reported</option>
          <option value="requested">Waiting for the buddy</option>
          <option value="active">Upcoming and in progress</option>
          <option value="all">All</option>
        </select>
      }
    >
      <ErrorBox text={list.error} />
      <div className="split">
        <div>
          {list.data?.items.length === 0 && <Empty>No bookings here.</Empty>}
          <table>
            <tbody>
              {list.data?.items.map((b) => (
                <tr key={b.id} className={`clickable ${open?.id === b.id ? "selected" : ""}`} onClick={() => setOpen(b)}>
                  <td>
                    <strong>{b.reference}</strong> <Badge tone={b.status === "disputed" ? "bad" : undefined}>{b.status}</Badge>
                    <div className="muted">
                      {b.traveller.displayName} with {b.buddy.displayName} · {fmtTime(b.start)} · {rupees(b.quote.total.amountMinor)}
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          {list.data?.page.hasMore && (
            <button className="secondary" onClick={() => setCursor(list.data?.page.nextCursor ?? undefined)}>Next page</button>
          )}
        </div>
        <div>{open ? <BookingDetail b={open} onResolved={() => { setOpen(null); void list.reload(); }} /> : <Empty>Pick a booking.</Empty>}</div>
      </div>
    </Page>
  );
}

function BookingDetail({ b, onResolved }: { b: Schemas["Booking"]; onResolved: () => void }) {
  const [refund, setRefund] = useState("0");
  const [note, setNote] = useState("");
  const act = useAction();
  const paid = b.payment?.paid.amountMinor ?? 0;
  const resolve = async () => {
    const paise = Math.round(parseFloat(refund || "0") * 100);
    if (!(paise >= 0) || paise > paid) return act.setError(`Refund must be between ₹0 and ${rupees(paid)}.`);
    if (!confirm(`Resolve ${b.reference} with a refund of ${rupees(paise)}? This moves money.`)) return;
    const ok = await act.run(() =>
      api().POST("/v1/admin/bookings/{id}/resolve", { params: { path: { id: b.id } }, body: { refundAmountMinor: paise, note } }),
    );
    if (ok) onResolved();
  };
  return (
    <div className="panel">
      <h2>
        {b.reference} <Badge>{b.status}</Badge>
      </h2>
      <dl className="kv">
        <dt>When</dt>
        <dd>
          {fmtTime(b.start)} – {fmtTime(b.end)}
        </dd>
        <dt>Traveller</dt>
        <dd>{b.traveller.displayName} <code>{b.traveller.id}</code></dd>
        <dt>Buddy</dt>
        <dd>{b.buddy.displayName} <code>{b.buddy.id}</code></dd>
        <dt>Where</dt>
        <dd>{b.place?.name ?? b.experience?.title ?? "—"}</dd>
        <dt>Price</dt>
        <dd>
          {rupees(b.quote.total.amountMinor)} ({b.quote.note})
        </dd>
        <dt>Paid</dt>
        <dd>{b.payment ? `${rupees(paid)}, refunded ${rupees(b.payment.refunded?.amountMinor)}` : "not paid"}</dd>
        {b.cancellation && (
          <>
            <dt>Cancelled</dt>
            <dd>
              by {b.cancellation.by}: {b.cancellation.reason} {b.cancellation.note}
            </dd>
          </>
        )}
        <dt>Notes</dt>
        <dd>
          traveller: {b.travellerNote || "—"}
          <br />
          buddy: {b.buddyNote || "—"}
        </dd>
      </dl>
      {b.status === "disputed" && (
        <>
          <h2>Resolve the problem report</h2>
          <p className="muted">The refund comes out of the buddy's share and the commission in proportion. See docs/runbooks/payments.md.</p>
          <div className="grid2">
            <Field label="Refund to the traveller (₹)">
              <input type="number" min="0" step="0.01" value={refund} onChange={(e) => setRefund(e.target.value)} />
            </Field>
          </div>
          <Field label="Note (kept on the booking)">
            <textarea value={note} onChange={(e) => setNote(e.target.value)} maxLength={500} />
          </Field>
          <ErrorBox text={act.error} />
          <button disabled={act.busy || note.trim().length < 5} onClick={resolve}>Resolve</button>
        </>
      )}
    </div>
  );
}

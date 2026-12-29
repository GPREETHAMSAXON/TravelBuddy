import { useState } from "react";
import { api, fmtTime, rupees } from "../api/client";
import { Badge, Empty, ErrorBox, Page, useAction, useLoad } from "../ui";

export function Money() {
  const list = useLoad(() => api().GET("/v1/admin/reconciliation"), []);
  const yesterday = new Date(Date.now() - 86400000).toISOString().slice(0, 10);
  const [day, setDay] = useState(yesterday);
  const act = useAction();
  const run = async () => {
    if (await act.run(() => api().POST("/v1/admin/reconciliation", { body: { date: day } }))) void list.reload();
  };
  return (
    <Page
      title="Money"
      actions={
        <>
          <input type="date" value={day} max={yesterday} onChange={(e) => setDay(e.target.value)} />
          <button disabled={act.busy} onClick={run}>Check this day again</button>
        </>
      }
    >
      <p className="muted">Each night the backend compares our ledger with the payment provider's settlement report. Mismatches page the on-call person.</p>
      <ErrorBox text={list.error || act.error} />
      {list.data?.items.length === 0 && <Empty>No checks have run yet.</Empty>}
      <table>
        <thead>
          <tr>
            <th>Day</th>
            <th>Result</th>
            <th>Payments checked</th>
            <th>Taken</th>
            <th>Refunded</th>
            <th>Provider fees</th>
            <th>Commission</th>
            <th>To buddies</th>
            <th>Checked at</th>
          </tr>
        </thead>
        <tbody>
          {list.data?.items.map((r) => (
            <tr key={r.day + r.at}>
              <td>{r.day}</td>
              <td>
                <Badge tone={r.status === "ok" ? "ok" : "bad"}>{r.status}</Badge>
                {r.mismatches.map((m) => (
                  <div key={m.bookingId + m.kind} className="muted">
                    {m.ref}: {m.kind} ours {rupees(m.ours)} / theirs {rupees(m.theirs)}
                  </div>
                ))}
              </td>
              <td>{r.checked}</td>
              <td>{rupees(r.totals.captured)}</td>
              <td>{rupees(r.totals.refunded)}</td>
              <td>{rupees(r.totals.fees)}</td>
              <td>{rupees(r.totals.commission)}</td>
              <td>{rupees(r.totals.toBuddies)}</td>
              <td>{fmtTime(r.at)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </Page>
  );
}

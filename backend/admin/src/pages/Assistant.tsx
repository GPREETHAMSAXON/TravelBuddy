import { useState } from "react";
import { api } from "../api/client";
import { ErrorBox, Page, useLoad } from "../ui";

export function Assistant() {
  const [days, setDays] = useState(14);
  const s = useLoad(() => api().GET("/v1/admin/assistant/stats", { params: { query: { days } } }), [days]);
  const items = s.data?.items ?? [];
  const total = items.reduce(
    (a, d) => ({ messages: a.messages + d.messages, cost: a.cost + d.costUsd, up: a.up + d.thumbsUp, down: a.down + d.thumbsDown }),
    { messages: 0, cost: 0, up: 0, down: 0 },
  );
  const max = Math.max(1, ...items.map((d) => d.messages));
  return (
    <Page
      title="Travel assistant"
      actions={
        <select value={days} onChange={(e) => setDays(Number(e.target.value))}>
          <option value={7}>Last 7 days</option>
          <option value={14}>Last 14 days</option>
          <option value={30}>Last 30 days</option>
          <option value={90}>Last 90 days</option>
        </select>
      }
    >
      <ErrorBox text={s.error} />
      <div className="tiles">
        <div className="tile"><span>Messages</span><strong>{total.messages}</strong></div>
        <div className="tile"><span>Model cost</span><strong>${total.cost.toFixed(2)}</strong></div>
        <div className="tile">
          <span>Thumbs up</span>
          <strong>{total.up + total.down ? Math.round((100 * total.up) / (total.up + total.down)) + "%" : "—"}</strong>
        </div>
      </div>
      <table>
        <thead>
          <tr>
            <th>Day</th>
            <th>People</th>
            <th>Messages</th>
            <th></th>
            <th>Cost</th>
            <th>👍 / 👎</th>
            <th>Failed</th>
            <th>Blocked</th>
            <th>Median reply</th>
          </tr>
        </thead>
        <tbody>
          {items.map((d) => (
            <tr key={d.day}>
              <td>{d.day}</td>
              <td>{d.users}</td>
              <td>{d.messages}</td>
              <td className="barcell">
                <div className="bar" style={{ width: `${(100 * d.messages) / max}%` }} />
              </td>
              <td>${d.costUsd.toFixed(2)}</td>
              <td>
                {d.thumbsUp} / {d.thumbsDown}
              </td>
              <td className={d.failedReplies ? "warn" : ""}>{d.failedReplies}</td>
              <td>{d.blockedReplies}</td>
              <td>{(d.medianLatencyMs / 1000).toFixed(1)} s</td>
            </tr>
          ))}
        </tbody>
      </table>
    </Page>
  );
}

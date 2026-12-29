import { useState } from "react";
import { api, fmtTime, type Schemas } from "../api/client";
import { Badge, Empty, ErrorBox, Field, Page, useAction } from "../ui";

type User = Schemas["AdminUser"];
type BadgeName = Schemas["BadgeName"];

export function Users() {
  const [q, setQ] = useState("");
  const [items, setItems] = useState<User[] | null>(null);
  const search = useAction();
  const find = async (e?: React.FormEvent) => {
    e?.preventDefault();
    await search.run(async () => {
      const r = await api().GET("/v1/admin/users", { params: { query: { q: q.trim() } } });
      if (r.data) setItems(r.data.items);
      return r;
    });
  };
  const replace = (u: User) => setItems((xs) => xs?.map((x) => (x.id === u.id ? u : x)) ?? null);
  return (
    <Page title="Users">
      <form className="row" onSubmit={find}>
        <input placeholder="Name, email, phone or user ID" value={q} onChange={(e) => setQ(e.target.value)} />
        <button disabled={search.busy || q.trim().length < 3}>Search</button>
      </form>
      <p className="muted">Every search is written to the audit log.</p>
      <ErrorBox text={search.error} />
      {items?.length === 0 && <Empty>No one matches.</Empty>}
      {items?.map((u) => <UserCard key={u.id} u={u} onChange={replace} />)}
    </Page>
  );
}

function UserCard({ u, onChange }: { u: User; onChange: (u: User) => void }) {
  const [reason, setReason] = useState("");
  const act = useAction();
  const status = async (to: "suspend" | "reinstate") => {
    if (!confirm(`${to === "suspend" ? "Suspend" : "Reinstate"} ${u.displayName}?`)) return;
    const path = to === "suspend" ? "/v1/admin/users/{userId}/suspend" : "/v1/admin/users/{userId}/reinstate";
    const ok = await act.run(() => api().POST(path, { params: { path: { userId: u.id } }, body: { reason } }));
    if (ok) {
      onChange({ ...u, status: to === "suspend" ? "suspended" : "active" });
      setReason("");
    }
  };
  const revoke = async (badge: BadgeName) => {
    if (!confirm(`Remove the ${badge} badge from ${u.displayName}?`)) return;
    const ok = await act.run(() =>
      api().POST("/v1/admin/users/{userId}/badges/{badge}/revoke", { params: { path: { userId: u.id, badge } }, body: { reason } }),
    );
    if (ok) onChange({ ...u, badges: u.badges.filter((b) => b !== badge) });
  };
  return (
    <div className="panel">
      <h2>
        {u.displayName} <Badge tone={u.status === "active" ? "ok" : "bad"}>{u.status}</Badge>{" "}
        {u.roles.map((r) => (
          <Badge key={r} tone="info">{r}</Badge>
        ))}
      </h2>
      <p className="muted">
        {u.email ?? "no email"} · {u.phone ?? "no phone"} · joined {fmtTime(u.createdAt)} · <code>{u.id}</code>
      </p>
      {u.status !== "deleted" && (
        <>
          <Field label="Reason (at least 10 characters, kept in the audit log)">
            <input value={reason} onChange={(e) => setReason(e.target.value)} maxLength={500} />
          </Field>
          <div className="row">
            {u.status === "active" ? (
              <button className="danger" disabled={act.busy || reason.trim().length < 10} onClick={() => status("suspend")}>Suspend</button>
            ) : (
              <button disabled={act.busy || reason.trim().length < 10} onClick={() => status("reinstate")}>Reinstate</button>
            )}
            {u.badges.map((b) => (
              <button key={b} className="secondary" disabled={act.busy || reason.trim().length < 10} onClick={() => revoke(b as BadgeName)}>
                Remove {b.replace("_", " ")}
              </button>
            ))}
          </div>
        </>
      )}
      <ErrorBox text={act.error} />
    </div>
  );
}

import { useState } from "react";
import { api, fmtTime, type Schemas } from "../api/client";
import { Badge, Empty, ErrorBox, Field, Page, useAction, useLoad } from "../ui";

const flagText: Record<string, string> = {
  document_failed: "Document check failed",
  document_unclear: "Document unclear",
  document_expired: "Document expired",
  face_mismatch: "Face doesn't match",
  liveness_failed: "Liveness failed",
  dob_mismatch: "Date of birth differs",
  profile_dob_missing: "No date of birth on profile",
  id_reused: "ID used on another account",
  provider_error: "Checking service failed",
  manual_check: "No automatic check: compare by eye",
};

export function Kyc() {
  const [status, setStatus] = useState<Schemas["VerificationStatusValue"]>("manual_review");
  const [open, setOpen] = useState<string>("");
  const list = useLoad(() => api().GET("/v1/admin/kyc/cases", { params: { query: { status } } }), [status]);
  return (
    <Page
      title="Identity checks"
      actions={
        <select value={status} onChange={(e) => setStatus(e.target.value as typeof status)}>
          <option value="manual_review">Waiting for review</option>
          <option value="approved">Approved</option>
          <option value="resubmission_required">Asked to resubmit</option>
          <option value="rejected">Rejected</option>
        </select>
      }
    >
      <ErrorBox text={list.error} />
      <div className="split">
        <div>
          {list.data?.items.length === 0 && <Empty>Nothing waiting. 🎉</Empty>}
          <table>
            <tbody>
              {list.data?.items.map((c) => (
                <tr key={c.id} className={`clickable ${open === c.id ? "selected" : ""}`} onClick={() => setOpen(c.id)}>
                  <td>
                    <strong>{c.displayName}</strong>
                    <div className="muted">
                      {c.kind === "buddy_identity" ? "Buddy" : "Traveller passport"} · {c.idType} · {fmtTime(c.submittedAt)}
                    </div>
                    {c.riskFlags.map((f) => (
                      <Badge key={f} tone={f === "manual_check" ? "info" : "warn"}>
                        {flagText[f] ?? f}
                      </Badge>
                    ))}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        <div>{open ? <KycCase id={open} onDecided={() => { setOpen(""); void list.reload(); }} /> : <Empty>Pick a case.</Empty>}</div>
      </div>
    </Page>
  );
}

function KycCase({ id, onDecided }: { id: string; onDecided: () => void }) {
  const c = useLoad(() => api().GET("/v1/admin/kyc/cases/{caseId}", { params: { path: { caseId: id } } }), [id]);
  const [reason, setReason] = useState("");
  const act = useAction();
  const decide = async (decision: Schemas["KycDecisionRequest"]["decision"]) => {
    if (decision !== "approve" && reason.trim().length < 5) return act.setError("Write the reason the user will see (5+ characters).");
    if (decision === "approve" && !confirm("Approve this identity? The person gets the verified badge.")) return;
    const ok = await act.run(() =>
      api().POST("/v1/admin/kyc/cases/{caseId}/decision", { params: { path: { caseId: id } }, body: { decision, reason: reason || undefined } }),
    );
    if (ok) onDecided();
  };
  if (c.error) return <ErrorBox text={c.error} />;
  const d = c.data;
  if (!d) return <Empty>Loading…</Empty>;
  return (
    <div className="panel">
      <h2>{d.displayName}</h2>
      <dl className="kv">
        <dt>Status</dt>
        <dd>{d.status}</dd>
        <dt>Document</dt>
        <dd>
          {d.idType} ending {d.idLast4 ?? "—"} {d.docCountry && `(${d.docCountry})`}
        </dd>
        <dt>Name on document</dt>
        <dd>{d.docName || "—"}</dd>
        <dt>Date of birth</dt>
        <dd>
          document {d.docDateOfBirth ?? "—"} · profile {d.profileDateOfBirth ?? "—"}
        </dd>
        <dt>Expiry</dt>
        <dd>{d.docExpiry ?? "—"}</dd>
        <dt>Automatic checks</dt>
        <dd>
          document {d.docVerdict ?? "not run"} · face {d.faceScore != null ? d.faceScore.toFixed(2) : "not run"} · liveness{" "}
          {d.livenessPassed == null ? "not run" : d.livenessPassed ? "passed" : "failed"}
        </dd>
      </dl>
      <h2>Photos</h2>
      {d.filesPurged ? (
        <Empty>Deleted after the retention period.</Empty>
      ) : (
        <div className="photos">
          {d.files.map((f) => (
            <figure key={f.role}>
              <a href={f.url} target="_blank" rel="noreferrer">
                <img src={f.url} alt={f.role} />
              </a>
              <figcaption>{f.role} (link valid 5 minutes)</figcaption>
            </figure>
          ))}
        </div>
      )}
      {d.status === "manual_review" && (
        <>
          <h2>Decision</h2>
          <Field label="Reason (shown to the person; needed to reject or ask again)">
            <textarea value={reason} onChange={(e) => setReason(e.target.value)} maxLength={500} />
          </Field>
          <ErrorBox text={act.error} />
          <div className="actions">
            <button disabled={act.busy} onClick={() => decide("approve")}>Approve</button>
            <button className="secondary" disabled={act.busy} onClick={() => decide("request_resubmission")}>Ask to resubmit</button>
            <button className="danger" disabled={act.busy} onClick={() => decide("reject")}>Reject</button>
          </div>
        </>
      )}
      <h2>History</h2>
      <table>
        <tbody>
          {d.events.map((e, i) => (
            <tr key={i}>
              <td className="muted">{fmtTime(e.at)}</td>
              <td>{e.actor}</td>
              <td>{e.event}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

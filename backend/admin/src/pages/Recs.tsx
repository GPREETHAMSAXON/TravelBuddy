import { api, fmtTime } from "../api/client";
import { Badge, Empty, ErrorBox, Page, useAction, useLoad } from "../ui";

const pct = (x: number) => `${Math.round(x * 100)}%`;

/** The recommender's training runs and their offline evaluation. */
export function Recs() {
  const list = useLoad(() => api().GET("/v1/admin/recommendations/models"), []);
  const act = useAction();
  const retrain = async () => {
    if (await act.run(() => api().POST("/v1/admin/recommendations/retrain"))) void list.reload();
  };
  return (
    <Page title="Recommendations" actions={<button disabled={act.busy} onClick={retrain}>{act.busy ? "Training…" : "Train now"}</button>}>
      <p className="muted">
        The model trains every night. Each run hides every traveller's latest save or trip and checks whether it lands in their top{" "}
        {list.data?.items[0]?.evaluation.k ?? 10}. It should beat "most popular" clearly; if it doesn't, the app is better off with
        popularity, and the data is too thin yet.
      </p>
      <ErrorBox text={list.error || act.error} />
      {list.data?.items.length === 0 && <Empty>No model yet. Train one, or wait for tonight's run.</Empty>}
      <table>
        <thead>
          <tr>
            <th>Trained</th>
            <th>Signals</th>
            <th>Travellers</th>
            <th>Items</th>
            <th>Hit rate: model / popular</th>
            <th>MRR: model / popular</th>
            <th>Coverage</th>
            <th></th>
          </tr>
        </thead>
        <tbody>
          {list.data?.items.map((m) => {
            const ev = m.evaluation;
            const better = ev.model.hitRate > ev.popularity.hitRate;
            return (
              <tr key={m.id}>
                <td>{fmtTime(m.trainedAt)}</td>
                <td>{m.interactions}</td>
                <td>{ev.travellers} of {m.travellers}</td>
                <td>{m.items}</td>
                <td>
                  {pct(ev.model.hitRate)} / {pct(ev.popularity.hitRate)}
                </td>
                <td>
                  {ev.model.mrr.toFixed(2)} / {ev.popularity.mrr.toFixed(2)}
                </td>
                <td>{pct(ev.model.coverage)}</td>
                <td>
                  {ev.travellers === 0 ? <Badge>no data</Badge> : better ? <Badge tone="ok">beats popular</Badge> : <Badge tone="warn">no better</Badge>}
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </Page>
  );
}

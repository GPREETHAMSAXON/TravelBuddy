import { useCallback, useEffect, useState } from "react";
import { api, hasSession, onSignOut, refresh, signOut, type Schemas } from "./api/client";
import { Assistant } from "./pages/Assistant";
import { Bookings } from "./pages/Bookings";
import { Catalog } from "./pages/Catalog";
import { Kyc } from "./pages/Kyc";
import { Login } from "./pages/Login";
import { Money } from "./pages/Money";
import { Recs } from "./pages/Recs";
import { Sos } from "./pages/Sos";
import { Users } from "./pages/Users";

const PAGES = [
  { id: "sos", label: "SOS" },
  { id: "kyc", label: "Verification" },
  { id: "bookings", label: "Bookings" },
  { id: "users", label: "Users" },
  { id: "catalog", label: "Cities and places" },
  { id: "money", label: "Money" },
  { id: "assistant", label: "Assistant" },
  { id: "recs", label: "Recommendations" },
] as const;
type PageId = (typeof PAGES)[number]["id"];

function currentPage(): PageId {
  const h = location.hash.replace(/^#\/?/, "");
  return (PAGES.find((p) => p.id === h)?.id ?? "sos") as PageId;
}

export function App() {
  const [me, setMe] = useState<Schemas["User"] | null>(null);
  const [checking, setChecking] = useState(true);
  const [page, setPage] = useState<PageId>(currentPage);
  const [openSos, setOpenSos] = useState(0);

  // A reload keeps the refresh token in sessionStorage; trade it for a session.
  useEffect(() => {
    void (async () => {
      if (hasSession() && (await refresh())) {
        const r = await api().GET("/v1/me");
        if (r.data?.roles.includes("admin")) setMe(r.data);
      }
      setChecking(false);
    })();
    const off = onSignOut(() => setMe(null));
    return () => {
      off();
    };
  }, []);

  useEffect(() => {
    const f = () => setPage(currentPage());
    addEventListener("hashchange", f);
    return () => removeEventListener("hashchange", f);
  }, []);

  // The open-SOS count shows in the menu on every page.
  const countSos = useCallback(async () => {
    const r = await api().GET("/v1/admin/sos", { params: { query: { status: "open" } } });
    if (r.data) setOpenSos(r.data.items.length);
  }, []);
  useEffect(() => {
    if (!me) return;
    void countSos();
    const t = setInterval(() => void countSos(), 15000);
    return () => clearInterval(t);
  }, [me, countSos]);

  if (checking) return <p className="empty">Loading…</p>;
  if (!me) return <Login onDone={setMe} />;

  return (
    <div className="shell">
      <nav className="side">
        <div className="brand">TravelBuddy admin</div>
        {PAGES.map((p) => (
          <a key={p.id} href={`#/${p.id}`} className={page === p.id ? "active" : ""}>
            {p.label}
            {p.id === "sos" && openSos > 0 && <span className="count">{openSos}</span>}
          </a>
        ))}
        <div className="who">
          {me.displayName}
          <button className="secondary" onClick={() => signOut()}>Sign out</button>
        </div>
      </nav>
      <main>
        {page === "sos" && <Sos onOpenCount={setOpenSos} />}
        {page === "kyc" && <Kyc />}
        {page === "bookings" && <Bookings />}
        {page === "users" && <Users />}
        {page === "catalog" && <Catalog />}
        {page === "money" && <Money />}
        {page === "assistant" && <Assistant />}
        {page === "recs" && <Recs />}
      </main>
    </div>
  );
}

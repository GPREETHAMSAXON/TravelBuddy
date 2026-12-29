package safety

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// Tracking is what the public live-tracking link shows. It holds no phone
// numbers, and no location once the incident is resolved.
type Tracking struct {
	Name           string     `json:"name"` // first name only
	Status         string     `json:"status"`
	OpenedAt       time.Time  `json:"openedAt"`
	ResolvedAt     *time.Time `json:"resolvedAt"`
	Outcome        *string    `json:"outcome"`
	Acknowledged   bool       `json:"supportAware"`
	LastLocation   *Fix       `json:"lastLocation"`
	Trail          []Fix      `json:"trail"` // newest first
	SignalLost     bool       `json:"signalLost"`
	EmergencyPhone string     `json:"emergencyNumber"`
	RefreshSecs    int        `json:"refreshSeconds"`
}

var errLinkGone = &Error{Status: 404, Code: "not-found", Detail: "this link has expired or is not valid"}

// Track resolves a tracking token.
func (s *Service) Track(ctx context.Context, token string) (*Tracking, error) {
	if len(token) != 22 {
		return nil, errLinkGone
	}
	var t Tracking
	var id, name string
	var resolved sql.NullTime
	var outcome sql.NullString
	var ack sql.NullTime
	var lastAt sql.NullTime
	err := s.pool.QueryRowContext(ctx, `
		SELECT i.id::text, u.display_name, i.status, i.opened_at, i.resolved_at, i.outcome, i.acknowledged_at, i.last_ping_at
		FROM safety.incidents i JOIN identity.users u ON u.id = i.user_id WHERE i.share_token = $1`, token).
		Scan(&id, &name, &t.Status, &t.OpenedAt, &resolved, &outcome, &ack, &lastAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errLinkGone
	}
	if err != nil {
		return nil, err
	}
	if resolved.Valid && s.now().Sub(resolved.Time) > LinkLifetime {
		return nil, errLinkGone
	}
	if f := strings.Fields(name); len(f) > 0 {
		t.Name = f[0]
	}
	t.Acknowledged = ack.Valid
	t.EmergencyPhone = "112"
	t.RefreshSecs = int(PingInterval / time.Second)
	t.Trail = []Fix{}
	if resolved.Valid {
		t.ResolvedAt = &resolved.Time
		t.Outcome = &outcome.String
		return &t, nil // location stops being shared once it's over
	}
	if t.Trail, err = s.trail(ctx, id, time.Hour, TrailLength); err != nil {
		return nil, err
	}
	if len(t.Trail) > 0 {
		f := t.Trail[0]
		t.LastLocation = &f
	}
	last := t.OpenedAt
	if lastAt.Valid {
		last = lastAt.Time
	}
	t.SignalLost = s.now().Sub(last) > SignalLostFor
	return &t, nil
}

// trackPage is the page behind the SMS link. It polls the JSON every few
// seconds and links to a map app; it loads nothing from other sites.
const trackPage = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex"><title>TravelBuddy SOS</title>
<style>
body{font:16px/1.45 system-ui,sans-serif;margin:0;background:#fff;color:#1b1f24}
header{background:#c62828;color:#fff;padding:1rem 1.25rem}
header h1{font-size:1.25rem;margin:0}
main{padding:1rem 1.25rem;max-width:36rem}
.big{font-size:1.1rem;font-weight:600}
.muted{color:#5b6470;font-size:.9rem}
a.btn{display:block;text-align:center;padding:.9rem;border-radius:.6rem;margin:.8rem 0;text-decoration:none;font-weight:600}
.map{background:#1565c0;color:#fff}.call{background:#fff;color:#c62828;border:2px solid #c62828}
.ok{background:#e8f5e9;padding:1rem;border-radius:.6rem}
ol{padding-left:1.2rem}
</style></head><body>
<header><h1 id="title">TravelBuddy SOS</h1></header>
<main>
<p id="status" class="big">Loading…</p>
<div id="where"></div>
<a class="btn call" href="tel:112">Call 112 (emergency)</a>
<p class="muted" id="ack"></p>
<details><summary class="muted">Recent positions</summary><ol id="trail"></ol></details>
<p class="muted">This page updates by itself. Only people with this link can see it, and it stops showing location once the SOS is closed.</p>
</main>
<script>
var token = location.pathname.split('/').pop();
function ago(t){var s=Math.round((Date.now()-new Date(t))/1000);return s<60?s+' s ago':Math.round(s/60)+' min ago';}
function el(id){return document.getElementById(id);}
function render(d){
  el('title').textContent = d.name + "'s SOS";
  if (d.status === 'resolved') {
    el('status').textContent = '';
    el('where').innerHTML = '<p class="ok big"></p>';
    el('where').firstChild.textContent = d.outcome === 'false_alarm' ? d.name + ' says it was a false alarm.' : d.name + ' is marked safe.';
    el('ack').textContent = ''; el('trail').textContent = '';
    return false;
  }
  el('status').textContent = d.name + ' pressed SOS ' + ago(d.openedAt) + '.';
  el('where').textContent = '';
  if (d.lastLocation) {
    var p = d.lastLocation, q = p.lat.toFixed(6) + ',' + p.lng.toFixed(6);
    var a = document.createElement('a'); a.className = 'btn map'; a.href = 'https://www.google.com/maps/search/?api=1&query=' + q;
    a.textContent = 'Open live location in Maps'; el('where').appendChild(a);
    var m = document.createElement('p'); m.className = 'muted';
    m.textContent = 'Last position ' + ago(p.at) + (p.accuracyM ? ', within ' + Math.round(p.accuracyM) + ' m' : '') + (d.signalLost ? '. Their phone has not reported for a while.' : '.');
    el('where').appendChild(m);
  } else {
    el('where').textContent = 'Waiting for their phone to share a location…';
  }
  el('ack').textContent = d.supportAware ? 'TravelBuddy support is handling this.' : 'TravelBuddy support has been alerted.';
  el('trail').textContent = '';
  (d.trail || []).slice(0, 20).forEach(function (f) {
    var li = document.createElement('li'); li.textContent = ago(f.at) + ': ' + f.lat.toFixed(5) + ', ' + f.lng.toFixed(5); el('trail').appendChild(li);
  });
  return true;
}
function poll(){
  fetch('/v1/track/' + encodeURIComponent(token), {cache: 'no-store'}).then(function (r) {
    if (r.status === 404) { el('status').textContent = 'This link has expired.'; return null; }
    return r.json();
  }).then(function (d) {
    if (d && render(d)) setTimeout(poll, (d.refreshSeconds || 10) * 1000);
  }).catch(function () { el('status').textContent = 'Reconnecting…'; setTimeout(poll, 5000); });
}
poll();
</script>
</body></html>`

"use client";

import { useEffect, useRef, useState } from "react";

interface ChangeEvent {
  org_id: string;
  project: string;
  id: string;
  sha: string;
  branch: string;
  what: string;
  status: string;
}

export default function LiveFeed() {
  const [events, setEvents] = useState<ChangeEvent[]>([]);
  const [connected, setConnected] = useState(false);
  const seen = useRef(new Set<string>());

  useEffect(() => {
    const es = new EventSource("/api/events");
    es.onopen = () => setConnected(true);
    es.onerror = () => setConnected(false);
    es.onmessage = (msg) => {
      try {
        const ev = JSON.parse(msg.data) as ChangeEvent;
        if (seen.current.has(ev.id)) return;
        seen.current.add(ev.id);
        setEvents((prev) => [ev, ...prev].slice(0, 20));
      } catch {
        // comment/ping lines never reach onmessage; ignore malformed payloads
      }
    };
    return () => es.close();
  }, []);

  return (
    <div className="card">
      <h2>
        Live feed{" "}
        <span className={`badge ${connected ? "ok" : "danger"}`} style={{ marginLeft: 8 }}>
          {connected ? "connected" : "disconnected"}
        </span>
      </h2>
      {events.length === 0 ? (
        <p className="muted">Waiting for changes…</p>
      ) : (
        <table>
          <thead><tr><th>Project</th><th>What</th><th>Branch</th><th>Status</th></tr></thead>
          <tbody>
            {events.map((ev) => (
              <tr key={ev.id}>
                <td><a href={`/projects/${encodeURIComponent(ev.project)}`}>{ev.project}</a></td>
                <td>{ev.what}</td>
                <td className="mono muted">{ev.branch}</td>
                <td><span className="badge">{ev.status}</span></td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </div>
  );
}

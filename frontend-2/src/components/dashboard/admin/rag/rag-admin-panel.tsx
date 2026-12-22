"use client";

import { useMemo, useState, useTransition } from "react";
import { useRouter } from "next/navigation";
import {
  Loader2,
  RefreshCw,
  Trash2,
  RotateCcw,
  Search,
  Plus,
  Database,
} from "lucide-react";
import { toast } from "react-toastify";
import {
  createRagDocumentAction,
  deleteRagDocumentAction,
  reindexRagDocumentAction,
  searchRagAction,
  syncRagAction,
} from "@/features/rag/actions";
import type { RagCitation, RagDocument, RagStatus, RagSyncResult } from "@/features/rag/types";

type Props = {
  status: RagStatus | null;
  statusError?: string;
  docs: RagDocument[];
};

export function RagAdminPanel({ status, statusError, docs: initialDocs }: Props) {
  const router = useRouter();
  const [pending, startTransition] = useTransition();
  const [docs, setDocs] = useState(initialDocs);
  const [syncResult, setSyncResult] = useState<RagSyncResult | null>(null);
  const [searchQuery, setSearchQuery] = useState("");
  const [searchHits, setSearchHits] = useState<RagCitation[]>([]);
  const [title, setTitle] = useState("");
  const [content, setContent] = useState("");
  const [language, setLanguage] = useState("en");
  const [sourceUrl, setSourceUrl] = useState("");

  const stats = useMemo(
    () => [
      { label: "Documents", value: status?.document_count ?? 0 },
      { label: "Indexed", value: status?.indexed_documents ?? 0 },
      { label: "Chunks", value: status?.chunk_count ?? 0 },
    ],
    [status],
  );

  const run = (fn: () => Promise<void>) => {
    startTransition(async () => {
      await fn();
      router.refresh();
    });
  };

  return (
    <div className="space-y-8">
      {/* Status */}
      <section className="rounded-3xl border border-border bg-fg/[0.03] p-5">
        <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
          <div>
            <h2 className="text-lg font-semibold">RAG status</h2>
            <p className="text-sm text-fg/60">
              {statusError
                ? statusError
                : status?.enabled
                  ? status.message || "RAG is ready."
                  : status?.message || "RAG is disabled."}
            </p>
          </div>
          <button
            type="button"
            disabled={pending || !status?.enabled}
            onClick={() =>
              run(async () => {
                const res = await syncRagAction();
                if (!res.success) {
                  toast.error(res.message ?? "Sync failed");
                  return;
                }
                setSyncResult(res.result ?? null);
                toast.success(res.message ?? "Sync completed");
              })
            }
            className="btn-grad inline-flex items-center gap-2 rounded-full px-4 py-2 text-sm font-semibold disabled:opacity-50"
          >
            {pending ? <Loader2 className="size-4 animate-spin" /> : <RefreshCw className="size-4" />}
            Sync public content
          </button>
        </div>

        <div className="grid gap-3 sm:grid-cols-3">
          {stats.map((s) => (
            <div key={s.label} className="rounded-2xl border border-border bg-bg px-4 py-3">
              <p className="text-xs text-fg/50">{s.label}</p>
              <p className="text-2xl font-semibold">{s.value}</p>
            </div>
          ))}
        </div>

        <div className="mt-4 grid gap-2 text-xs text-fg/60 sm:grid-cols-2">
          <p>Vector store: {status?.vector_store || "—"}</p>
          <p>Chat model: {status?.chat_model || "—"}</p>
          <p>Embedding: {status?.embedding_model || "—"} ({status?.embedding_dimensions ?? "—"}d)</p>
          <p>
            Last indexed:{" "}
            {status?.last_indexed_at
              ? new Date(status.last_indexed_at).toLocaleString()
              : "—"}
          </p>
        </div>

        {syncResult && (
          <div className="mt-4 rounded-xl border border-border bg-bg p-3 text-sm">
            <p className="font-medium">Last sync</p>
            <p className="text-fg/70">
              seen {syncResult.documents_seen} · created {syncResult.created} · updated{" "}
              {syncResult.updated} · unchanged {syncResult.unchanged} · removed{" "}
              {syncResult.removed} · failed {syncResult.failed} · {syncResult.duration_ms}ms
            </p>
            {syncResult.errors?.length ? (
              <ul className="mt-2 list-disc pl-5 text-xs text-destructive">
                {syncResult.errors.map((e) => (
                  <li key={e}>{e}</li>
                ))}
              </ul>
            ) : null}
          </div>
        )}
      </section>

      {/* Manual document */}
      <section className="rounded-3xl border border-border p-5">
        <h2 className="mb-3 flex items-center gap-2 text-lg font-semibold">
          <Plus className="size-5" /> Add manual document
        </h2>
        <div className="grid gap-3">
          <input
            value={title}
            onChange={(e) => setTitle(e.target.value)}
            placeholder="Title"
            className="rounded-xl border border-border bg-transparent px-3 py-2 text-sm outline-none focus:border-primary"
          />
          <textarea
            value={content}
            onChange={(e) => setContent(e.target.value)}
            placeholder="Content to index…"
            rows={5}
            className="rounded-xl border border-border bg-transparent px-3 py-2 text-sm outline-none focus:border-primary"
          />
          <div className="grid gap-3 sm:grid-cols-2">
            <input
              value={language}
              onChange={(e) => setLanguage(e.target.value)}
              placeholder="Language (en)"
              className="rounded-xl border border-border bg-transparent px-3 py-2 text-sm outline-none focus:border-primary"
            />
            <input
              value={sourceUrl}
              onChange={(e) => setSourceUrl(e.target.value)}
              placeholder="Source URL (optional)"
              className="rounded-xl border border-border bg-transparent px-3 py-2 text-sm outline-none focus:border-primary"
            />
          </div>
          <button
            type="button"
            disabled={pending || !title.trim() || !content.trim() || !status?.enabled}
            onClick={() =>
              run(async () => {
                const res = await createRagDocumentAction({
                  title,
                  content,
                  language,
                  source_url: sourceUrl,
                });
                if (!res.success) {
                  toast.error(res.message ?? "Failed");
                  return;
                }
                toast.success(res.message ?? "Indexed");
                if (res.doc) setDocs((prev) => [res.doc!, ...prev]);
                setTitle("");
                setContent("");
                setSourceUrl("");
              })
            }
            className="btn-grad inline-flex w-fit items-center gap-2 rounded-full px-5 py-2.5 text-sm font-semibold disabled:opacity-50"
          >
            {pending ? <Loader2 className="size-4 animate-spin" /> : <Database className="size-4" />}
            Index document
          </button>
        </div>
      </section>

      {/* Retrieval test */}
      <section className="rounded-3xl border border-border p-5">
        <h2 className="mb-3 flex items-center gap-2 text-lg font-semibold">
          <Search className="size-5" /> Retrieval test
        </h2>
        <div className="flex flex-col gap-3 sm:flex-row">
          <input
            value={searchQuery}
            onChange={(e) => setSearchQuery(e.target.value)}
            placeholder="Search indexed knowledge…"
            className="flex-1 rounded-xl border border-border bg-transparent px-3 py-2 text-sm outline-none focus:border-primary"
          />
          <button
            type="button"
            disabled={pending || !searchQuery.trim() || !status?.enabled}
            onClick={() =>
              run(async () => {
                const res = await searchRagAction({ query: searchQuery, top_k: 6 });
                if (!res.success) {
                  toast.error(res.message ?? "Search failed");
                  return;
                }
                setSearchHits(res.data?.results ?? []);
              })
            }
            className="inline-flex items-center justify-center gap-2 rounded-full border border-border px-4 py-2 text-sm font-medium hover:bg-fg/5 disabled:opacity-50"
          >
            Search
          </button>
        </div>
        {searchHits.length > 0 && (
          <ul className="mt-4 space-y-2">
            {searchHits.map((h) => (
              <li key={`${h.document_id}-${h.index}`} className="rounded-xl border border-border p-3 text-sm">
                <p className="font-medium">
                  [{h.index}] {h.title}{" "}
                  <span className="text-xs text-fg/50">score {h.score}</span>
                </p>
                <p className="mt-1 text-fg/70">{h.excerpt}</p>
              </li>
            ))}
          </ul>
        )}
      </section>

      {/* Documents */}
      <section className="rounded-3xl border border-border p-5">
        <h2 className="mb-4 text-lg font-semibold">Documents ({docs.length})</h2>
        {docs.length === 0 ? (
          <p className="text-sm text-fg/60">No documents yet. Run sync or add a manual document.</p>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full min-w-[720px] text-left text-sm">
              <thead className="border-b border-border text-xs uppercase text-fg/50">
                <tr>
                  <th className="px-2 py-2">Title</th>
                  <th className="px-2 py-2">Type</th>
                  <th className="px-2 py-2">Status</th>
                  <th className="px-2 py-2">Chunks</th>
                  <th className="px-2 py-2">Lang</th>
                  <th className="px-2 py-2 text-right">Actions</th>
                </tr>
              </thead>
              <tbody>
                {docs.map((d) => (
                  <tr key={d.id} className="border-b border-border/60">
                    <td className="px-2 py-3">
                      <p className="font-medium">{d.title}</p>
                      {d.error_message ? (
                        <p className="mt-0.5 text-xs text-destructive">{d.error_message}</p>
                      ) : null}
                    </td>
                    <td className="px-2 py-3 text-fg/70">{d.source_type}</td>
                    <td className="px-2 py-3">
                      <span
                        className={`rounded-full px-2 py-0.5 text-xs ${
                          d.status === "indexed"
                            ? "bg-emerald-500/15 text-emerald-600"
                            : d.status === "failed"
                              ? "bg-destructive/15 text-destructive"
                              : "bg-fg/10 text-fg/70"
                        }`}
                      >
                        {d.status}
                      </span>
                    </td>
                    <td className="px-2 py-3">{d.chunk_count}</td>
                    <td className="px-2 py-3">{d.language}</td>
                    <td className="px-2 py-3">
                      <div className="flex justify-end gap-1">
                        <button
                          type="button"
                          title="Reindex"
                          disabled={pending}
                          onClick={() =>
                            run(async () => {
                              const res = await reindexRagDocumentAction(d.id);
                              if (!res.success) {
                                toast.error(res.message ?? "Reindex failed");
                                return;
                              }
                              toast.success(res.message ?? "Reindexed");
                              if (res.doc) {
                                setDocs((prev) => prev.map((x) => (x.id === d.id ? res.doc! : x)));
                              }
                            })
                          }
                          className="rounded-lg p-2 hover:bg-fg/5 disabled:opacity-50"
                        >
                          <RotateCcw className="size-4" />
                        </button>
                        <button
                          type="button"
                          title="Delete"
                          disabled={pending}
                          onClick={() =>
                            run(async () => {
                              if (!confirm(`Delete “${d.title}”?`)) return;
                              const res = await deleteRagDocumentAction(d.id);
                              if (!res.success) {
                                toast.error(res.message ?? "Delete failed");
                                return;
                              }
                              setDocs((prev) => prev.filter((x) => x.id !== d.id));
                              toast.success(res.message ?? "Deleted");
                            })
                          }
                          className="rounded-lg p-2 text-destructive hover:bg-destructive/10 disabled:opacity-50"
                        >
                          <Trash2 className="size-4" />
                        </button>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>
    </div>
  );
}

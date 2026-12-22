import type { Metadata } from "next";
import { AlertTriangle } from "lucide-react";
import { PageHeader } from "@/components/dashboard/shared/page-header";
import { EmptyState } from "@/components/dashboard/shared/empty-state";
import { RagAdminPanel } from "@/components/dashboard/admin/rag/rag-admin-panel";
import { getRagDocumentsAction, getRagStatusAction } from "@/features/rag/actions";

export const metadata: Metadata = { title: "RAG Assistant" };

export default async function AdminRagPage() {
  const [statusRes, docsRes] = await Promise.all([
    getRagStatusAction(),
    getRagDocumentsAction({ page: 1, limit: 50 }),
  ]);

  const status = statusRes.status ?? null;
  const docs = docsRes.docs ?? [];

  return (
    <div>
      <PageHeader
        title="RAG Assistant"
        subtitle="Index site content and manage the public chat knowledge base."
      />

      {!statusRes.success && !docsRes.success ? (
        <EmptyState
          icon={AlertTriangle}
          title="Could not load RAG"
          description={statusRes.message || docsRes.message || "Unknown error"}
        />
      ) : (
        <RagAdminPanel
          status={status}
          statusError={statusRes.success ? undefined : statusRes.message}
          docs={docs}
        />
      )}
    </div>
  );
}

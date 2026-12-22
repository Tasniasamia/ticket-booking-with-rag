export const instant = false;
import { Footer } from "@/components/shared/footer";
import { Header } from "@/components/shared/header";
import { RagChatWidget } from "@/components/shared/rag-chat-widget";

export default function PublicLayout({ children }: { children: React.ReactNode }) {
  return (
    <div className="page-glow flex min-h-screen flex-col">
      <Header />
      <main className="flex-1">{children}</main>
      <Footer />
      <RagChatWidget />
    </div>
  );
}

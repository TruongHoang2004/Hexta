import type { Metadata } from "next";
import Link from "next/link";
import { LegalLayout } from "@/components/legal-layout";

export const metadata: Metadata = {
  title: "Chính Sách Bảo Mật | Privacy Policy | Hexta",
  description:
    "Cách Hexta thu thập, sử dụng, lưu trữ và xóa dữ liệu, bao gồm dữ liệu từ Facebook Page và Messenger. How Hexta collects, uses, stores and deletes data, including Facebook Page and Messenger data.",
  alternates: {
    canonical: "https://hexta.org/privacy",
  },
  openGraph: {
    title: "Chính Sách Bảo Mật | Privacy Policy | Hexta",
    description: "Dữ liệu Hexta xử lý, mục đích, thời gian lưu và cách yêu cầu xóa.",
    url: "https://hexta.org/privacy",
    siteName: "Hexta",
  },
};

function Section({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <section className="space-y-3">
      <h2 className="text-xl sm:text-2xl font-bold text-foreground tracking-tight">{title}</h2>
      <div className="space-y-3 text-sm sm:text-base leading-relaxed text-muted">{children}</div>
    </section>
  );
}

function Item({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <li>
      <strong className="text-foreground">{label}</strong> {children}
    </li>
  );
}

const list = "list-disc pl-6 space-y-2";
const mail = (
  <a href="mailto:contact@hexta.org" className="underline text-primary">
    contact@hexta.org
  </a>
);

export default function PrivacyPage() {
  return (
    <LegalLayout
      title="Chính Sách Bảo Mật Thông Tin"
      subtitle="Hexta là nền tảng giúp doanh nghiệp nhỏ quản lý đơn hàng và trả lời khách hàng trên Facebook Messenger và Telegram. Chính sách này giải thích dữ liệu chúng tôi xử lý, lý do, thời gian lưu và cách yêu cầu xóa."
      lastUpdated="06/12/2026"
      readTime="6 phút"
    >
      <div className="space-y-8 text-foreground/90">
        <p className="text-sm text-muted">
          English version below: <a href="#english" className="underline text-primary">Privacy Policy (English)</a>.
        </p>

        <Section title="1. Dữ liệu chúng tôi thu thập">
          <ul className={list}>
            <Item label="Tài khoản:">tên hiển thị, email, mật khẩu (chỉ lưu dạng băm), vai trò trong doanh nghiệp.</Item>
            <Item label="Dữ liệu nghiệp vụ do doanh nghiệp nhập:">sản phẩm, khách hàng, đơn hàng, quy trình công việc, tài liệu tri thức.</Item>
            <Item label="Dữ liệu từ Facebook Page khi doanh nghiệp kết nối:">
              mã và tên Page; mã truy cập của Page (được mã hóa AES-256-GCM khi lưu); tin nhắn Messenger mà khách gửi tới Page và
              tin trả lời của Page; tệp đính kèm trong tin nhắn; mã định danh người dùng theo Page (PSID), tên hiển thị và ảnh đại diện
              của người nhắn tin.
            </Item>
            <Item label="Dữ liệu từ Telegram Bot khi doanh nghiệp kết nối:">mã bot, tin nhắn và tệp đính kèm gửi tới bot, tên hiển thị của người nhắn.</Item>
            <Item label="Nhật ký kỹ thuật:">địa chỉ IP, thời điểm đăng nhập, mã lỗi. Nhật ký không ghi nội dung tin nhắn hay mã truy cập.</Item>
          </ul>
        </Section>

        <Section title="2. Mục đích sử dụng">
          <p>Chúng tôi chỉ dùng dữ liệu để cung cấp dịch vụ cho doanh nghiệp đã kết nối kênh:</p>
          <ul className={list}>
            <li>Hiển thị tin nhắn của khách trong hộp thư Hexta để nhân viên doanh nghiệp đọc và trả lời.</li>
            <li>Gửi tin trả lời của doanh nghiệp tới khách qua Messenger hoặc Telegram.</li>
            <li>
              Khi doanh nghiệp bật trợ lý AI: đề xuất câu trả lời dựa trên dữ liệu sản phẩm và chính sách của chính doanh nghiệp đó.
              Câu trả lời do AI soạn chờ nhân viên duyệt trước khi gửi, trừ các mẫu trả lời doanh nghiệp đã duyệt sẵn.
            </li>
            <li>Lập đơn hàng, theo dõi công việc và thống kê vận hành cho doanh nghiệp.</li>
          </ul>
          <p>
            Chúng tôi không bán dữ liệu, không dùng dữ liệu cho quảng cáo, không dùng dữ liệu để huấn luyện mô hình AI, và không chia sẻ dữ
            liệu của doanh nghiệp này cho doanh nghiệp khác. Dữ liệu của mỗi doanh nghiệp được cô lập.
          </p>
        </Section>

        <Section title="3. Bên xử lý dữ liệu thay mặt chúng tôi">
          <ul className={list}>
            <Item label="Anthropic (Claude):">soạn đề xuất câu trả lời khi doanh nghiệp bật trợ lý AI.</Item>
            <Item label="TypeSafe (Jev):">
              phân loại ý định tin nhắn khi doanh nghiệp bật trợ lý AI. Số điện thoại, email và địa chỉ được che trước khi gửi.
            </Item>
            <Item label="Cloudflare R2:">lưu tệp đính kèm của tin nhắn.</Item>
            <Item label="Meta và Telegram:">nhận và gửi tin nhắn theo yêu cầu của doanh nghiệp.</Item>
          </ul>
        </Section>

        <Section title="4. Thời gian lưu trữ">
          <ul className={list}>
            <li>Tin nhắn và dữ liệu nghiệp vụ được lưu khi tài khoản doanh nghiệp còn hoạt động.</li>
            <li>Tệp đính kèm được tự động xóa sau 180 ngày.</li>
            <li>Khi doanh nghiệp ngắt kết nối Facebook Page, mã truy cập của Page bị xóa ngay và Hexta hủy đăng ký nhận tin từ Page đó.</li>
            <li>Khi có yêu cầu xóa, dữ liệu được xóa trong vòng 30 ngày (xem mục 5).</li>
          </ul>
        </Section>

        <Section title="5. Quyền của bạn và cách yêu cầu xóa dữ liệu">
          <p>
            Bạn có quyền xem, sửa hoặc yêu cầu xóa dữ liệu của mình. Hướng dẫn chi tiết, kể cả cho người đã nhắn tin tới một Page dùng
            Hexta, có tại trang{" "}
            <Link href="/data-deletion" className="underline text-primary">
              Hướng dẫn xóa dữ liệu
            </Link>
            .
          </p>
        </Section>

        <Section title="6. Bảo mật">
          <p>
            Mã truy cập kênh được mã hóa khi lưu. Mỗi yêu cầu được kiểm tra quyền thành viên của doanh nghiệp tại thời điểm thực hiện.
            Webhook từ Meta được xác thực bằng chữ ký. Kết nối tới dịch vụ dùng HTTPS.
          </p>
        </Section>

        <Section title="7. Liên hệ">
          <p>Mọi câu hỏi hoặc yêu cầu về dữ liệu: {mail}.</p>
        </Section>

        <hr className="border-border" />

        <div id="english" className="space-y-8 scroll-mt-24">
          <h2 className="text-2xl sm:text-3xl font-bold text-foreground tracking-tight">Privacy Policy (English)</h2>
          <p className="text-sm sm:text-base leading-relaxed text-muted">
            Hexta helps small businesses manage orders and reply to customers on Facebook Messenger and Telegram. This policy explains what
            data we process, why, how long we keep it and how to request deletion. Last updated: December 6, 2026.
          </p>

          <Section title="1. Data we collect">
            <ul className={list}>
              <Item label="Accounts:">display name, email, password (stored only as a hash), role in the business.</Item>
              <Item label="Business data entered by the business:">products, customers, orders, workflows, knowledge documents.</Item>
              <Item label="Facebook Page data, when a business connects a Page:">
                Page ID and name; the Page access token (encrypted with AES-256-GCM at rest); Messenger messages people send to the Page
                and the Page&apos;s replies; message attachments; the page-scoped user ID (PSID), display name and profile picture of the
                person messaging the Page.
              </Item>
              <Item label="Telegram bot data, when a business connects a bot:">bot ID, messages and attachments sent to the bot, sender display name.</Item>
              <Item label="Technical logs:">IP address, sign-in times, error codes. Logs do not contain message content or access tokens.</Item>
            </ul>
          </Section>

          <Section title="2. How we use data">
            <p>We use data only to provide the service to the business that connected the channel:</p>
            <ul className={list}>
              <li>Show customers&apos; messages in the Hexta inbox so the business&apos;s staff can read and answer them.</li>
              <li>Send the business&apos;s replies to customers through Messenger or Telegram.</li>
              <li>
                When the business turns on the AI assistant: suggest replies grounded in that business&apos;s own product and policy data.
                AI-written replies wait for staff approval before they are sent, except reply templates the business approved in advance.
              </li>
              <li>Create orders, track work and report operations for the business.</li>
            </ul>
            <p>
              We do not sell data, use it for advertising, use it to train AI models, or share one business&apos;s data with another
              business. Each business&apos;s data is isolated.
            </p>
          </Section>

          <Section title="3. Service providers">
            <ul className={list}>
              <Item label="Anthropic (Claude):">drafts reply suggestions when the business turns on the AI assistant.</Item>
              <Item label="TypeSafe (Jev):">
                classifies message intent when the business turns on the AI assistant. Phone numbers, emails and addresses are masked
                before sending.
              </Item>
              <Item label="Cloudflare R2:">stores message attachments.</Item>
              <Item label="Meta and Telegram:">receive and deliver messages on the business&apos;s behalf.</Item>
            </ul>
          </Section>

          <Section title="4. Retention">
            <ul className={list}>
              <li>Messages and business data are kept while the business account is active.</li>
              <li>Attachments are deleted automatically after 180 days.</li>
              <li>When a business disconnects a Facebook Page, the Page access token is deleted immediately and Hexta unsubscribes from the Page.</li>
              <li>Deletion requests are completed within 30 days (see section 5).</li>
            </ul>
          </Section>

          <Section title="5. Your rights and data deletion">
            <p>
              You can access, correct or ask us to delete your data. Step-by-step instructions, including for people who messaged a Page
              that uses Hexta, are on the{" "}
              <Link href="/data-deletion#english" className="underline text-primary">
                Data Deletion Instructions
              </Link>{" "}
              page.
            </p>
          </Section>

          <Section title="6. Security">
            <p>
              Channel access tokens are encrypted at rest. Every request is checked against the business membership at the time it is
              made. Webhooks from Meta are verified by signature. Connections use HTTPS.
            </p>
          </Section>

          <Section title="7. Contact">
            <p>Questions or data requests: {mail}.</p>
          </Section>
        </div>
      </div>
    </LegalLayout>
  );
}

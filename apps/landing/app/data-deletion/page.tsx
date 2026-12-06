import type { Metadata } from "next";
import Link from "next/link";
import { LegalLayout } from "@/components/legal-layout";

export const metadata: Metadata = {
  title: "Hướng Dẫn Xóa Dữ Liệu | Data Deletion Instructions | Hexta",
  description:
    "Cách yêu cầu xóa dữ liệu khỏi Hexta, kể cả dữ liệu Facebook và Messenger. How to request deletion of your data from Hexta, including Facebook and Messenger data.",
  alternates: {
    canonical: "https://hexta.org/data-deletion",
  },
};

const steps = "list-decimal pl-6 space-y-2 text-sm sm:text-base text-muted";
const h2 = "text-xl sm:text-2xl font-bold text-foreground tracking-tight";
const p = "text-sm sm:text-base leading-relaxed text-muted";
const mail = (
  <a href="mailto:contact@hexta.org" className="underline text-primary">
    contact@hexta.org
  </a>
);

export default function DataDeletionPage() {
  return (
    <LegalLayout
      title="Hướng Dẫn Xóa Dữ Liệu"
      subtitle="Cách yêu cầu Hexta xóa dữ liệu của bạn, gồm dữ liệu có từ Facebook Page và Messenger. Yêu cầu được hoàn tất trong vòng 30 ngày."
      lastUpdated="06/12/2026"
      readTime="3 phút"
    >
      <div className="space-y-8 text-foreground/90">
        <p className="text-sm text-muted">
          English version below: <a href="#english" className="underline text-primary">Data Deletion Instructions (English)</a>.
        </p>

        <section className="space-y-3">
          <h2 className={h2}>Doanh nghiệp đã kết nối Facebook Page</h2>
          <ol className={steps}>
            <li>Đăng nhập app.hexta.org, mở mục Kênh kết nối, chọn Page và bấm Ngắt kết nối. Mã truy cập của Page bị xóa ngay.</li>
            <li>
              Để xóa toàn bộ tin nhắn, khách hàng và dữ liệu khác của doanh nghiệp, chủ doanh nghiệp gửi email tới {mail} từ email của tài
              khoản, tiêu đề &quot;Yêu cầu xóa dữ liệu&quot;, kèm tên doanh nghiệp trên Hexta.
            </li>
            <li>Bạn có thể gỡ Hexta khỏi Facebook tại Cài đặt Facebook › Bảo mật và đăng nhập › Ứng dụng và trang web.</li>
          </ol>
        </section>

        <section className="space-y-3">
          <h2 className={h2}>Người đã nhắn tin tới một Page dùng Hexta</h2>
          <p className={p}>
            Gửi email tới {mail} với tiêu đề &quot;Yêu cầu xóa dữ liệu&quot;, ghi tên Page bạn đã nhắn tin và tên Facebook của bạn. Chúng tôi
            xóa tin nhắn, tên và ảnh đại diện của bạn mà Hexta lưu cho Page đó, đồng thời báo cho doanh nghiệp sở hữu Page.
          </p>
        </section>

        <section className="space-y-3">
          <h2 className={h2}>Sau khi gửi yêu cầu</h2>
          <p className={p}>
            Chúng tôi xác nhận đã nhận trong vòng 3 ngày làm việc, xóa dữ liệu trong vòng 30 ngày và gửi email xác nhận khi hoàn tất. Chi
            tiết dữ liệu được xử lý có tại{" "}
            <Link href="/privacy" className="underline text-primary">
              Chính sách bảo mật
            </Link>
            .
          </p>
        </section>

        <hr className="border-border" />

        <div id="english" className="space-y-8 scroll-mt-24">
          <h2 className="text-2xl sm:text-3xl font-bold text-foreground tracking-tight">Data Deletion Instructions (English)</h2>

          <section className="space-y-3">
            <h2 className={h2}>Businesses that connected a Facebook Page</h2>
            <ol className={steps}>
              <li>Sign in at app.hexta.org, open Channels, select the Page and click Disconnect. The Page access token is deleted immediately.</li>
              <li>
                To delete all messages, customers and other data of the business, the business owner emails {mail} from the account&apos;s
                email address with the subject &quot;Data deletion request&quot; and the business name in Hexta.
              </li>
              <li>You can also remove Hexta in Facebook Settings › Security and login › Apps and websites.</li>
            </ol>
          </section>

          <section className="space-y-3">
            <h2 className={h2}>People who messaged a Page that uses Hexta</h2>
            <p className={p}>
              Email {mail} with the subject &quot;Data deletion request&quot;, the name of the Page you messaged and your Facebook name. We
              delete the messages, name and profile picture Hexta stores for you for that Page and notify the business that owns the Page.
            </p>
          </section>

          <section className="space-y-3">
            <h2 className={h2}>After you send a request</h2>
            <p className={p}>
              We acknowledge the request within 3 business days, delete the data within 30 days and email you when it is done. Details of
              the data we process are in the{" "}
              <Link href="/privacy#english" className="underline text-primary">
                Privacy Policy
              </Link>
              .
            </p>
          </section>
        </div>
      </div>
    </LegalLayout>
  );
}

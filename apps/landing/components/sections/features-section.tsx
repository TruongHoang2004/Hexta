import {
  Inbox,
  Bot,
  BookOpen,
  Zap,
  ShoppingBag,
  Boxes,
  PenSquare,
  CalendarClock,
  ClipboardCheck,
  Library,
  Layers,
  Sparkles,
  LayoutDashboard,
  Building2,
} from "lucide-react";

const GROUPS = [
  {
    id: "sales",
    label: "Bán hàng & chăm sóc khách",
    tagline: "Từ tin nhắn đầu tiên đến đơn hàng được bàn giao",
    tone: "primary" as const,
    items: [
      {
        icon: Inbox,
        title: "Hộp thư chung đa kênh",
        description:
          "Tin nhắn Facebook Messenger và Telegram về một nơi. Mỗi hội thoại có người nhận rõ ràng, lịch sử tư vấn được lưu cùng hồ sơ khách.",
      },
      {
        icon: Bot,
        title: "Bot trả lời theo luật của bạn",
        description:
          "Tạo bot cho từng kênh, đặt phạm vi được trả lời. Bot chỉ trả lời trong khuôn khổ bạn cho phép và dừng ngay khi nhân viên nhận hội thoại.",
      },
      {
        icon: BookOpen,
        title: "Kho kiến thức & kịch bản",
        description:
          "Soạn sẵn bảng size, chính sách, câu hỏi thường gặp và kịch bản tư vấn để bot và nhân viên cùng dùng một nguồn đúng.",
      },
      {
        icon: Zap,
        title: "Trả lời nhanh",
        description:
          "Mẫu câu trả lời dùng lại được, chèn vào khung chat chỉ với vài phím.",
      },
      {
        icon: ShoppingBag,
        title: "Đơn nháp từ hội thoại",
        description:
          "Sản phẩm, số điện thoại, địa chỉ được trích xuất thành đơn nháp. Nhân viên kiểm tra và xác nhận trước khi thành đơn chính thức.",
      },
      {
        icon: Boxes,
        title: "Sản phẩm & bàn giao công việc",
        description:
          "Danh mục sản phẩm và chuỗi việc chuẩn bị, đóng gói, giao vận. Mỗi bước một người chịu trách nhiệm, bàn giao khi người nhận xác nhận.",
      },
    ],
  },
  {
    id: "publishing",
    label: "Đăng bài & nội dung",
    tagline: "Lên lịch, duyệt và đăng bài đa định dạng lên Facebook Page",
    tone: "accent" as const,
    items: [
      {
        icon: PenSquare,
        title: "Soạn bài đa định dạng",
        description:
          "Văn bản, liên kết, ảnh đơn, album tới 10 ảnh, video và Reels. Chọn một hoặc nhiều Page để đăng cùng lúc.",
      },
      {
        icon: CalendarClock,
        title: "Lên lịch & lịch nội dung",
        description:
          "Hẹn giờ đăng, xem toàn bộ bài theo lịch tuần/tháng. Bài lỗi tự thử lại theo khoảng giãn cách, không đăng trùng.",
      },
      {
        icon: ClipboardCheck,
        title: "Quy trình duyệt bài",
        description:
          "Biên tập viên soạn, người duyệt xác nhận trước khi đăng. Duyệt hoặc từ chối từng bài hay hàng loạt, kèm ghi chú.",
      },
      {
        icon: Library,
        title: "Thư viện nội dung",
        description:
          "Lưu mẫu bài, hình ảnh và caption dùng lại. Một mục thư viện có thể nhân thành nhiều bài chỉ với một thao tác.",
      },
      {
        icon: Layers,
        title: "Đăng hàng loạt",
        description:
          "Đưa hàng chục mục tới nhiều Page, xem trước kế hoạch rồi đăng. Hệ thống tự xếp khung giờ và tránh dồn bài cùng lúc.",
      },
      {
        icon: Sparkles,
        title: "AI gợi ý caption",
        description:
          "AI đề xuất nội dung bên cạnh bản nháp của bạn. Chỉ thay thế khi bạn đồng ý, không tự lưu hay đăng.",
      },
    ],
  },
];

const FOUNDATION = [
  {
    icon: LayoutDashboard,
    title: "Tổng quan vận hành",
    description: "Nhìn một màn hình để biết hội thoại, đơn hàng và bài đăng đang ở đâu.",
  },
  {
    icon: Building2,
    title: "Nhiều doanh nghiệp, tách biệt dữ liệu",
    description:
      "Mỗi doanh nghiệp là một không gian làm việc riêng, phân quyền chủ sở hữu, quản trị và nhân viên.",
  },
];

export function FeaturesSection() {
  return (
    <section id="features" className="py-20 md:py-28 relative">
      <div className="max-w-7xl mx-auto px-4 sm:px-6 lg:px-8">
        <div className="text-center max-w-3xl mx-auto space-y-4 mb-16">
          <div className="inline-flex items-center gap-1.5 px-3 py-1 rounded-full bg-primary/10 text-primary text-xs font-semibold">
            <span>Tính năng</span>
          </div>
          <h2 className="text-3xl sm:text-4xl md:text-5xl font-extrabold text-foreground tracking-tight">
            Hai nửa của một cửa hàng online, <br className="hidden sm:inline" />
            <span className="text-gradient">trên cùng một nền tảng</span>
          </h2>
          <p className="text-base sm:text-lg text-muted">
            Kéo khách bằng nội dung, chốt khách bằng tư vấn. Hexta gom cả hai để bạn không phải nhảy giữa nhiều công cụ.
          </p>
        </div>

        <div className="space-y-16">
          {GROUPS.map((group) => {
            const isViolet = group.tone === "accent";
            return (
              <div key={group.id} id={group.id === "publishing" ? "publishing-features" : undefined}>
                <div className="flex flex-col sm:flex-row sm:items-end sm:justify-between gap-2 mb-6">
                  <div>
                    <h3
                      className={`text-xl sm:text-2xl font-bold ${
                        isViolet ? "text-primary" : "text-primary"
                      }`}
                    >
                      {group.label}
                    </h3>
                    <p className="text-sm text-muted mt-1">{group.tagline}</p>
                  </div>
                </div>
                <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-5">
                  {group.items.map((item) => {
                    const Icon = item.icon;
                    return (
                      <div
                        key={item.title}
                        className={`p-6 rounded-2xl border border-border bg-surface space-y-3 shadow-2xs transition-colors card-glow ${
                          isViolet ? "hover:border-primary/40" : "hover:border-primary/40"
                        }`}
                      >
                        <div
                          className={`w-11 h-11 rounded-xl flex items-center justify-center ${
                            isViolet
                              ? "bg-primary/10 text-primary"
                              : "bg-primary/10 text-primary"
                          }`}
                        >
                          <Icon className="w-5 h-5" />
                        </div>
                        <h4 className="text-base font-bold text-foreground">{item.title}</h4>
                        <p className="text-sm text-muted leading-relaxed">{item.description}</p>
                      </div>
                    );
                  })}
                </div>
              </div>
            );
          })}

          <div>
            <h3 className="text-xl sm:text-2xl font-bold text-foreground mb-6">Nền tảng chung</h3>
            <div className="grid grid-cols-1 md:grid-cols-2 gap-5">
              {FOUNDATION.map((item) => {
                const Icon = item.icon;
                return (
                  <div
                    key={item.title}
                    className="p-6 rounded-2xl border border-border bg-surface/60 flex items-start gap-4"
                  >
                    <div className="w-11 h-11 rounded-xl bg-muted/15 text-foreground flex items-center justify-center shrink-0">
                      <Icon className="w-5 h-5" />
                    </div>
                    <div className="space-y-1">
                      <h4 className="text-base font-bold text-foreground">{item.title}</h4>
                      <p className="text-sm text-muted leading-relaxed">{item.description}</p>
                    </div>
                  </div>
                );
              })}
            </div>
          </div>
        </div>
      </div>
    </section>
  );
}

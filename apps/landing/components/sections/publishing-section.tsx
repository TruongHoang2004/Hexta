import { CalendarClock, Check, Clock, Film, Image as ImageIcon, ShieldCheck, Send, UserCheck } from "lucide-react";

const STEPS = [
  { icon: ImageIcon, title: "Soạn bài", text: "Chữ, ảnh, album, video hoặc Reels; thêm caption do AI gợi ý nếu muốn." },
  { icon: UserCheck, title: "Gửi duyệt", text: "Người có quyền duyệt xem và xác nhận trước khi bài được lên lịch." },
  { icon: CalendarClock, title: "Lên lịch", text: "Chọn Page và giờ đăng. Mọi bài hiện trên lịch nội dung chung." },
  { icon: Send, title: "Đăng & theo dõi", text: "Hệ thống đăng đúng giờ, ghi lại kết quả và tự thử lại khi lỗi tạm thời." },
];

const CALENDAR = [
  { day: "T2", posts: [{ t: "09:00", label: "Ra mắt bộ sưu tập", kind: "album", status: "done" }] },
  { day: "T3", posts: [] },
  { day: "T4", posts: [{ t: "12:30", label: "Reels: phối đồ linen", kind: "reel", status: "scheduled" }] },
  {
    day: "T5",
    posts: [
      { t: "08:00", label: "Flash sale cuối tuần", kind: "text", status: "approval" },
      { t: "20:00", label: "Cảm ơn khách hàng", kind: "photo", status: "scheduled" },
    ],
  },
  { day: "T6", posts: [{ t: "10:00", label: "Hướng dẫn chọn size", kind: "video", status: "scheduled" }] },
];

const STATUS_STYLE: Record<string, string> = {
  done: "bg-emerald-500/10 text-emerald-700 dark:text-emerald-400",
  scheduled: "bg-primary/10 text-primary",
  approval: "bg-amber-500/10 text-amber-700 dark:text-amber-400",
};
const STATUS_LABEL: Record<string, string> = {
  done: "Đã đăng",
  scheduled: "Đã lên lịch",
  approval: "Chờ duyệt",
};

export function PublishingSection() {
  return (
    <section id="publishing" className="py-20 md:py-28 bg-surface/40 border-y border-border relative">
      <div className="max-w-7xl mx-auto px-4 sm:px-6 lg:px-8">
        <div className="text-center max-w-3xl mx-auto space-y-4 mb-16">
          <div className="inline-flex items-center gap-1.5 px-3 py-1 rounded-full bg-primary/10 text-primary text-xs font-semibold">
            <CalendarClock className="w-3.5 h-3.5" />
            <span>Đăng bài & nội dung</span>
          </div>
          <h2 className="text-3xl sm:text-4xl md:text-5xl font-extrabold text-foreground tracking-tight">
            Lên lịch, duyệt và đăng bài <br className="hidden sm:inline" />
            <span className="text-gradient">không cần mở thêm công cụ</span>
          </h2>
          <p className="text-base sm:text-lg text-muted">
            Toàn bộ khả năng đăng bài của PostPilot nay nằm ngay trong Hexta, dùng chung tài khoản, Page đã kết nối và phân quyền với phần tư vấn bán hàng.
          </p>
        </div>

        <div className="grid grid-cols-1 lg:grid-cols-12 gap-10 items-start">
          {/* Workflow steps */}
          <ol className="lg:col-span-5 space-y-4">
            {STEPS.map((s, i) => {
              const Icon = s.icon;
              return (
                <li key={s.title} className="flex gap-4 p-5 rounded-2xl border border-border bg-surface shadow-2xs card-glow">
                  <div className="w-11 h-11 rounded-xl bg-primary/10 text-primary flex items-center justify-center shrink-0">
                    <Icon className="w-5 h-5" />
                  </div>
                  <div className="space-y-1">
                    <div className="text-sm font-bold text-foreground">
                      <span className="font-mono text-muted/50 mr-2">0{i + 1}</span>
                      {s.title}
                    </div>
                    <p className="text-sm text-muted leading-relaxed">{s.text}</p>
                  </div>
                </li>
              );
            })}
            <li className="flex items-start gap-3 p-4 rounded-xl border border-primary/20 bg-primary/5 text-sm text-muted">
              <ShieldCheck className="w-5 h-5 text-primary shrink-0 mt-0.5" />
              <span>
                Chống đăng trùng: nếu có sự cố giữa chừng, hệ thống đánh dấu &ldquo;chưa rõ&rdquo; để người phụ trách kiểm tra thay vì tự đăng lần hai.
              </span>
            </li>
          </ol>

          {/* Calendar mockup */}
          <div className="lg:col-span-7 rounded-2xl border border-border bg-surface p-5 sm:p-6 shadow-xl space-y-4">
            <div className="flex items-center justify-between border-b border-border/80 pb-3">
              <div className="flex items-center gap-2 text-xs font-semibold text-foreground">
                <CalendarClock className="w-4 h-4 text-primary" />
                Lịch nội dung · Tuần này
              </div>
              <span className="text-[11px] font-mono text-muted bg-muted/10 px-2 py-0.5 rounded">Ví dụ minh họa</span>
            </div>

            <div className="grid grid-cols-5 gap-2">
              {CALENDAR.map((col) => (
                <div key={col.day} className="space-y-2 min-w-0">
                  <div className="text-[11px] font-semibold text-muted text-center">{col.day}</div>
                  <div className="space-y-2 min-h-[160px]">
                    {col.posts.map((p) => (
                      <div key={p.t} className="p-2 rounded-lg border border-border/80 bg-background/60 space-y-1.5">
                        <div className="flex items-center gap-1 text-[10px] text-muted font-mono">
                          <Clock className="w-3 h-3" />
                          {p.t}
                          {p.kind === "reel" || p.kind === "video" ? (
                            <Film className="w-3 h-3 ml-auto" />
                          ) : (
                            <ImageIcon className="w-3 h-3 ml-auto" />
                          )}
                        </div>
                        <p className="text-[11px] text-foreground leading-snug line-clamp-2">{p.label}</p>
                        <span className={`inline-block text-[9px] font-medium px-1.5 py-0.5 rounded ${STATUS_STYLE[p.status]}`}>
                          {STATUS_LABEL[p.status]}
                        </span>
                      </div>
                    ))}
                  </div>
                </div>
              ))}
            </div>

            <div className="flex flex-wrap items-center gap-x-4 gap-y-1.5 pt-3 border-t border-border/70 text-[11px] text-muted">
              {["Facebook Page", "Ảnh, album, video, Reels", "Nhiều Page một lần"].map((t) => (
                <span key={t} className="flex items-center gap-1.5">
                  <Check className="w-3.5 h-3.5 text-primary" />
                  {t}
                </span>
              ))}
            </div>
          </div>
        </div>
      </div>
    </section>
  );
}

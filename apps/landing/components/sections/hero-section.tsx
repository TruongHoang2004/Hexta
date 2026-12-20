"use client";

import * as React from "react";
import { ArrowDown, CheckCircle2, MessageSquare, ShoppingBag, GitFork, UserCheck } from "lucide-react";
import { APP_LOGIN_URL } from "@/lib/app-url";

export function HeroSection() {
  const scrollTo = (id: string) => (e: React.MouseEvent<HTMLAnchorElement>) => {
    e.preventDefault();
    const el = document.getElementById(id);
    if (el) {
      el.scrollIntoView({ behavior: "smooth" });
    }
  };

  return (
    <section className="relative pt-28 pb-16 md:pt-36 md:pb-24 overflow-hidden">
      <div className="absolute inset-0 bg-grid -z-20 pointer-events-none" />

      <div className="max-w-7xl mx-auto px-4 sm:px-6 lg:px-8">
        <div className="grid grid-cols-1 lg:grid-cols-12 gap-10 lg:gap-12 items-center">
          {/* Left Column: Headline, Copy & CTAs */}
          <div className="lg:col-span-7 space-y-6 text-left">
            {/* Main Headline */}
            <h1 className="text-3xl sm:text-4xl md:text-5xl lg:text-[54px] font-extrabold tracking-tight text-foreground leading-[1.18]">
              Tư vấn, bán hàng và đăng bài. <br />
              <span className="text-gradient">
                Một nền tảng cho cửa hàng online.
              </span>
            </h1>

            {/* Subhead */}
            <p className="text-base sm:text-lg text-muted leading-relaxed max-w-2xl">
              Hexta gom hộp thư đa kênh, bot AI, đơn hàng và bàn giao công việc cùng lịch đăng bài, duyệt nội dung và đăng hàng loạt lên Facebook Page. Mỗi bước có người phụ trách rõ ràng; AI đề xuất, con người quyết định.
            </p>

            {/* CTAs */}
            <div className="flex flex-col sm:flex-row items-stretch sm:items-center gap-3 pt-2">
              <a
                href="#features"
                onClick={scrollTo("features")}
                className="inline-flex items-center justify-center gap-2 px-6 py-3.5 text-sm font-semibold text-primary-foreground bg-primary hover:bg-primary-hover rounded-xl shadow-xs transition-all cursor-pointer"
              >
                <span>Khám phá tính năng</span>
                <ArrowDown className="w-4 h-4" />
              </a>

              <a
                href="#publishing"
                onClick={scrollTo("publishing")}
                className="inline-flex items-center justify-center gap-2 px-5 py-3.5 text-sm font-medium text-foreground bg-surface border border-border hover:bg-surface-hover rounded-xl transition-all cursor-pointer"
              >
                <span>Xem lịch đăng bài</span>
              </a>

              <a
                href={APP_LOGIN_URL}
                className="inline-flex items-center justify-center gap-2 px-5 py-3.5 text-sm font-medium text-foreground bg-surface border border-border hover:bg-surface-hover rounded-xl transition-all cursor-pointer"
              >
                <span>Vào ứng dụng</span>
              </a>
            </div>

            {/* Key Assurance Points */}
            <div className="pt-4 grid grid-cols-1 sm:grid-cols-3 gap-3 text-xs text-muted border-t border-border/70">
              <div className="flex items-center gap-2">
                <CheckCircle2 className="w-4 h-4 text-primary shrink-0" />
                <span>Tin nhắn, đơn hàng, bài đăng một nơi</span>
              </div>
              <div className="flex items-center gap-2">
                <CheckCircle2 className="w-4 h-4 text-primary shrink-0" />
                <span>AI đề xuất, nhân viên duyệt</span>
              </div>
              <div className="flex items-center gap-2">
                <CheckCircle2 className="w-4 h-4 text-primary shrink-0" />
                <span>Rõ người phụ trách từng bước</span>
              </div>
            </div>
          </div>

          {/* Right Column: Visual Product Workflow Mockup (Desktop) */}
          <div className="lg:col-span-5 w-full">
            <div className="rounded-2xl border border-border bg-surface p-5 sm:p-6 shadow-sm space-y-4">
              {/* Mockup Header */}
              <div className="flex items-center justify-between border-b border-border/80 pb-3">
                <div className="flex items-center gap-2">
                  <span className="w-2.5 h-2.5 rounded-full bg-emerald-500" />
                  <span className="text-xs font-semibold text-foreground">
                    Đơn hàng #HX-1048
                  </span>
                </div>
                <span className="text-[11px] font-mono text-muted bg-muted/10 px-2 py-0.5 rounded">
                  Ví dụ minh họa
                </span>
              </div>

              {/* Step 1: Customer Consultation */}
              <div className="p-3.5 rounded-xl border border-border/80 bg-background/60 space-y-2">
                <div className="flex items-center justify-between text-xs">
                  <div className="flex items-center gap-2 text-foreground font-semibold">
                    <MessageSquare className="w-4 h-4 text-primary" />
                    <span>1. Hội thoại tư vấn</span>
                  </div>
                  <span className="text-[11px] text-primary font-medium bg-primary/10 px-2 py-0.5 rounded">
                    Nhân viên tư vấn: Mai Trần
                  </span>
                </div>
                <p className="text-xs text-muted italic line-clamp-1 bg-surface p-2 rounded border border-border/40">
                  &ldquo;Shop còn set áo linen trắng size M không, mai mình cần gấp nhé?&rdquo;
                </p>
              </div>

              {/* Step 2: Order Created */}
              <div className="p-3.5 rounded-xl border border-border/80 bg-background/60 space-y-2">
                <div className="flex items-center justify-between text-xs">
                  <div className="flex items-center gap-2 text-foreground font-semibold">
                    <ShoppingBag className="w-4 h-4 text-amber-500" />
                    <span>2. Xác nhận đơn hàng</span>
                  </div>
                  <span className="text-[11px] text-amber-600 dark:text-amber-400 font-medium bg-amber-500/10 px-2 py-0.5 rounded">
                    Đã xác nhận thông tin
                  </span>
                </div>
                <div className="text-xs text-muted flex items-center justify-between bg-surface p-2 rounded border border-border/40">
                  <span>01x Set Linen Trắng (M) • COD 480.000đ</span>
                  <span className="font-semibold text-foreground">Đơn chính thức</span>
                </div>
              </div>

              {/* Step 3: Sequential Work Assigned */}
              <div className="p-3.5 rounded-xl border border-primary/40 bg-primary/5 space-y-2">
                <div className="flex items-center justify-between text-xs">
                  <div className="flex items-center gap-2 text-primary font-semibold">
                    <GitFork className="w-4 h-4" />
                    <span>3. Bàn giao công việc</span>
                  </div>
                  <span className="text-[11px] font-medium text-primary bg-primary/15 px-2 py-0.5 rounded flex items-center gap-1">
                    <UserCheck className="w-3 h-3" />
                    Người nhận: Lê Tuấn (Kho)
                  </span>
                </div>
                <div className="text-xs text-muted bg-surface p-2 rounded border border-border/40 space-y-1">
                  <div className="flex justify-between font-medium text-foreground">
                    <span>Đóng gói &amp; dán vận đơn</span>
                    <span className="text-primary">Đang thực hiện</span>
                  </div>
                  <p className="text-[11px] text-muted">
                    Lê Tuấn đã nhận bàn giao từ Mai Trần • Đã lưu lịch sử
                  </p>
                </div>
              </div>

              {/* Mockup note */}
              <div className="text-[11px] text-center text-muted-light pt-1">
                Ví dụ một đơn hàng được bàn giao qua từng bước trong Hexta
              </div>
            </div>
          </div>
        </div>
      </div>
    </section>
  );
}

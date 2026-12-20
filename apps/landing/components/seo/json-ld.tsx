interface FaqItem {
  question: string;
  answer: string;
}

export function JsonLd({ faqs }: { faqs?: FaqItem[] }) {
  const organizationSchema = {
    "@context": "https://schema.org",
    "@type": "Organization",
    name: "Hexta",
    url: "https://hexta.org",
    logo: "https://hexta.org/brand/hexta-light.png",
    description:
      "Hộp thư đa kênh, bot AI, đơn hàng và bàn giao công việc cho doanh nghiệp nhỏ.",
  };

  const websiteSchema = {
    "@context": "https://schema.org",
    "@type": "WebSite",
    name: "Hexta - Tư vấn, bán hàng và bàn giao việc",
    url: "https://hexta.org",
  };

  const softwareSchema = {
    "@context": "https://schema.org",
    "@type": "SoftwareApplication",
    name: "Hexta",
    applicationCategory: "BusinessApplication",
    operatingSystem: "Web Browser",
    softwareVersion: "Thử nghiệm",
  };

  const faqSchema =
    faqs && faqs.length > 0
      ? {
          "@context": "https://schema.org",
          "@type": "FAQPage",
          mainEntity: faqs.map((faq) => ({
            "@type": "Question",
            name: faq.question,
            acceptedAnswer: {
              "@type": "Answer",
              text: faq.answer,
            },
          })),
        }
      : null;

  return (
    <>
      <script
        type="application/ld+json"
        dangerouslySetInnerHTML={{ __html: JSON.stringify(organizationSchema) }}
      />
      <script
        type="application/ld+json"
        dangerouslySetInnerHTML={{ __html: JSON.stringify(websiteSchema) }}
      />
      <script
        type="application/ld+json"
        dangerouslySetInnerHTML={{ __html: JSON.stringify(softwareSchema) }}
      />
      {faqSchema && (
        <script
          type="application/ld+json"
          dangerouslySetInnerHTML={{ __html: JSON.stringify(faqSchema) }}
        />
      )}
    </>
  );
}

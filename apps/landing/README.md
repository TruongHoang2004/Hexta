# Landing site (`hexta.org`)

The public marketing site for Hexta. It is a static Next.js 16 app (App Router, Tailwind CSS 4, `@hexta/ui`) with Vietnamese content. It has no backend and reads no environment variables.

## Pages

| Route | Content |
| --- | --- |
| `/` | Home: hero, problems, values, demo mockup, controlled AI, roles, FAQ, call to action |
| `/privacy` | Privacy policy (includes the Facebook and Messenger data Hexta handles) |
| `/data-deletion` | How to request deletion of data, including Facebook data |
| `/terms` | Terms of service (draft) |
| `/cookies` | Cookie policy |
| `/security` | Data safety principles |

`app/sitemap.ts` and `app/robots.ts` generate `/sitemap.xml` and `/robots.txt`. Add a new page to `sitemap.ts` too. Page metadata, Open Graph tags and the JSON-LD data (`components/seo/json-ld.tsx`: Organization, WebSite, SoftwareApplication and the FAQ) use the fixed URL `https://hexta.org`.

## Layout

```
apps/landing/
├── app/                 # routes, layout (metadata, theme), sitemap, robots, globals.css
├── components/
│   ├── sections/        # one file per home page section
│   ├── seo/json-ld.tsx  # structured data
│   ├── navbar.tsx, footer.tsx, legal-layout.tsx, brand-logo.tsx
│   └── icons/           # social icons
└── public/brand/        # logos (hexta-light, hexta-dark, hexta-icon)
```

## Run

From the repository root:

```sh
pnpm --filter landing dev     # development server (Next.js default port 3000)
pnpm --filter landing lint
pnpm --filter landing build
pnpm --filter landing start
```

`next dev` uses port 3000, the same as `apps/web`; to run both, start it on another port (`pnpm --filter landing exec next dev -p 3003`).

## Deploy

The site is built from this directory (`pnpm --filter landing build`) and served on `hexta.org`. The domain is set in the code (`metadataBase`, sitemap, robots), so a deployment on another domain needs those changed.

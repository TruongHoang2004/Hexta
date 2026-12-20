/** Public URL of the Hexta web app; override per environment with NEXT_PUBLIC_APP_URL. */
export const APP_URL = (process.env.NEXT_PUBLIC_APP_URL ?? "https://app.hexta.org").replace(/\/$/, "");
export const APP_LOGIN_URL = `${APP_URL}/login`;
export const APP_REGISTER_URL = `${APP_URL}/register`;

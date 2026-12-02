import packageJson from "../../package.json";

import { t } from "@/i18n";

const currentYear = new Date().getFullYear();

export const APP_CONFIG = {
  name: "Crowther's Security",
  version: packageJson.version,
  copyright: `© ${currentYear}, Crowther's Security.`,
  meta: {
    title: t("Crowther's Security — Autonomous Security Console"),
    description: t("Console for Crowther's Security's LLM-driven autonomous security operations platform"),
  },
};
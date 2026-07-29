(() => {
  "use strict";

  const cta = document.querySelector("[data-download-cta]");
  if (!cta) return;

  const userAgent = navigator.userAgent || "";
  const userAgentData = navigator.userAgentData;
  const platform = (userAgentData && userAgentData.platform) || navigator.platform || "";

  let platformKey = "";
  let platformLabel = "";

  if (/mac/i.test(platform) && !(navigator.maxTouchPoints > 1 && /MacIntel/i.test(platform))) {
    platformKey = "macos";
    platformLabel = "macOS";
  } else if (/linux/i.test(platform) && !/android/i.test(userAgent)) {
    platformKey = "linux";
    platformLabel = "Linux";
  } else if (/win/i.test(platform)) {
    platformKey = "windows";
    platformLabel = "Windows";
  }

  if (!platformKey) return;

  const platformGroup = document.querySelector(`[data-platform="${platformKey}"]`);
  if (!platformGroup) return;

  const ctaLabel = cta.querySelector("span");
  if (ctaLabel) ctaLabel.textContent = `Download for ${platformLabel}`;
  cta.href = `#${platformGroup.id}`;
  cta.setAttribute("aria-label", `Choose a tkctx download for ${platformLabel}`);

  platformGroup.classList.add("is-recommended");
  const badge = platformGroup.querySelector("[data-recommended-badge]");
  if (badge) badge.hidden = false;
})();

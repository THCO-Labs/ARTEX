(() => {
  const root = document.documentElement;
  function updateIcon() {
    const icon = document.querySelector('link[rel="icon"]');
    if (icon) {
      const iconPath = root.classList.contains("dark") ? "/atom-tab-dark.svg" : "/atom-tab-light.svg";
      icon.setAttribute("href", iconPath);
    }
  }
  new MutationObserver(updateIcon).observe(root, { attributes: true, attributeFilter: ["class"] });
  updateIcon();
})();

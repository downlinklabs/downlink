FROM node:23-bookworm-slim AS base

WORKDIR /app

RUN apt-get update && apt-get install -y \
    libnss3 \
    libatk-bridge2.0-0 \
    libx11-xcb1 \
    libxcomposite1 \
    libxdamage1 \
    libxrandr2 \
    libgbm1 \
    libgtk-3-0 \
    libasound2 \
    libxshmfence1 \
    libdrm2 \
    libxfixes3 \
    libxext6 \
    libxrender1 \
    fonts-liberation \
    ca-certificates \
    wget \
    && rm -rf /var/lib/apt/lists/*


FROM base AS build

COPY playwright-runner/package.json ./

RUN npm install

RUN npx playwright install chromium


FROM base AS runtime

WORKDIR /app

COPY --from=build /app/node_modules ./node_modules
COPY --from=build /root/.cache/ms-playwright /root/.cache/ms-playwright
COPY playwright-runner/playwright.config.ts .

CMD ["npx", "playwright", "test"]

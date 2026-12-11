FROM mcr.microsoft.com/playwright:v1.65.2-noble
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci --omit=dev --ignore-scripts && chown -R 1000:1000 /app
COPY render.mjs ./
USER 1000:1000
ENTRYPOINT ["node", "/app/render.mjs"]

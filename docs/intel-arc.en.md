# Running on Intel Arc / Core Ultra

**Русская версия:** [Запуск на Intel Arc / Core Ultra](intel-arc.md).

On an Intel Core Ultra 7 268V laptop with integrated Intel Arc graphics, use native Linux Docker Engine, Compose v2 and the Ollama Vulkan backend. See the [Compose profiles](compose.md) for the image version. Device passthrough via `/dev/dri` is intended for native Linux. Docker Desktop VM and WSL2 have not been verified. This profile leaves the processor's NPU unused.

## Prepare Ubuntu

Use a supported Ubuntu release with current firmware, kernel and Intel Vulkan driver. For Lunar Lake on Ubuntu 24.04, Intel specifies the HWE kernel. Follow [Intel’s installation instructions](https://dgpu-docs.intel.com/installation-guides/installing-packages-from-the-intel-ppa.html) for your OS version. Reboot after updating the kernel, then check the host:

```bash
sudo apt update
sudo apt install mesa-vulkan-drivers vulkan-tools
uname -r
ls -l /dev/dri
vulkaninfo --summary
```

Look for a render node under `/dev/dri` and an Intel Arc device in the Vulkan summary. Entries for `llvmpipe` or `lavapipe` indicate software rendering. If Arc is missing, fix the host driver or kernel first. The Intel configuration requires neither NVIDIA Container Toolkit, `/dev/kfd`, nor privileged mode.

The repository’s `Dockerfile.ollama-intel` installs or updates `mesa-vulkan-drivers` from the pinned Ollama image’s Ubuntu repositories. The Vulkan loader/backend and the Intel installable client driver (ICD) are separate components. Mesa may already be present in the base image. To pick up Ubuntu’s Mesa updates with the configuration below, run `docker compose build --pull --no-cache ollama`, then apply the rebuilt image with `docker compose up -d --no-deps --force-recreate --wait ollama`.

## First startup

Run the commands from the repository root in one terminal. First copy `.env.example` to `.env` and replace the password and token as described in the root README. Set `COMPOSE_FILE` so that subsequent commands use the Intel override:

```bash
export COMPOSE_FILE=compose.yml:compose.intel.yml
docker compose config --quiet
docker compose up -d --build --wait postgres ollama
docker compose exec ollama ollama pull bge-m3:567m
docker compose exec ollama ollama pull qwen2.5:7b
docker compose --profile tools run --rm model-info
```

Copy the full digests from `model-info` to `.env` alongside the model names:

```dotenv
PROJECT_CREATOR_EMBEDDING_MODEL=bge-m3:567m
PROJECT_CREATOR_EMBEDDING_DIGEST=sha256:full-embedding-digest
PROJECT_CREATOR_GENERATOR_MODEL=qwen2.5:7b
PROJECT_CREATOR_GENERATOR_DIGEST=sha256:full-generator-digest
```

```bash
docker compose up -d --build --wait
docker compose ps
```

Open http://localhost:3000 (or the configured `APP_PORT`). Set `COMPOSE_FILE` again in each new terminal, or pass `docker compose -f compose.yml -f compose.intel.yml ...` each time. Use the Intel override on its own. The separate `compose.gpu.yml` override is for NVIDIA. This configuration shares models, APIs, health checks and volumes with the standard stack. Ollama’s port stays internal and cloud fallback stays disabled.

## Verify GPU use on the laptop

Create a project and requirements, then start indexing and analysis through the interface as described in the README. While a request is running, run the following in a second terminal:

```bash
export COMPOSE_FILE=compose.yml:compose.intel.yml
docker compose exec ollama ollama ps
docker compose logs --tail=200 ollama
docker stats --no-stream
```

Look in the logs for the Vulkan device name Intel Arc and the number of layers offloaded to the GPU. The `PROCESSOR` column in `ollama ps` should show GPU or CPU/GPU. Check both embeddings and generation requests. Container readiness alone does not demonstrate acceleration. If the model has already unloaded, repeat the request and immediately check `ps`. A software Vulkan renderer runs on the CPU.

The Intel override sets `OLLAMA_IGPU_ENABLE=1` for the integrated Arc and restricts Vulkan discovery to the Intel ICD. When `GGML_VK_VISIBLE_DEVICES` is unset or empty, Vulkan ID `0` selects the first Intel Vulkan device discovered. With multiple Intel GPUs, find the desired adapter’s ID in the Ollama logs, set it in `.env`, and run `docker compose up -d --force-recreate ollama`. Vulkan IDs may differ from `renderD*` numbers. A successful `docker compose config`, a reachable API and a selected ID confirm the configuration. Verify offload during a request using the logs and `ollama ps`.

Integrated Arc graphics share system memory. The weights account for only part of memory consumption. The generator currently uses a 32,768-token context, and the OS, database and build also need memory. The configuration allows one loaded model and one concurrent request. Measure throughput and the available GPU memory budget on the 268V itself. Full GPU offload and a particular speed are not guaranteed. Memory pressure can cause partial offload, CPU execution or an error. Start with one project and short requirements, and monitor RAM, swap and logs.

## Troubleshooting and switching back to CPU

- If `/dev/dri` is missing, check the host kernel, firmware and Intel driver.
- For permission errors, check the render node’s permissions and the rootless Docker configuration. Avoid global `chmod 777` or privileged mode.
- If the host sees the Intel device but the container does not, rebuild the Intel image with updated packages, then inspect `docker compose config` and the Ollama logs.
- For CPU-only execution, check that the selected Vulkan ID belongs to an Intel GPU. Check available memory and offload messages. The health check probes only the API.

To return to the standard stack while preserving the data:

```bash
export COMPOSE_FILE=compose.yml:compose.cpu.yml
docker compose up -d --force-recreate ollama
docker compose up -d --wait
```

Keep the Compose project directory and name and retain `.env`. Avoid `down --volumes`. CI checks the merged configuration, builds the Intel image and verifies the ICD. Verifying acceleration requires Intel Arc hardware and the separate on-device check above.

See [Ollama Docker and Vulkan](https://docs.ollama.com/docker), [Ollama GPU support](https://docs.ollama.com/gpu) and [Intel graphics drivers](https://dgpu-docs.intel.com/driver/client/overview.html).

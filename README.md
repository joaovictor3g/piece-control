# Controle Remoto

Transforma o celular em mouse, teclado e controle de mídia/energia do PC com Windows.
Um `.exe` único fica na bandeja do sistema; o celular abre uma página web (sem instalar app).

## Usar

1. Copie `dist/ControleRemoto.exe` para uma pasta fixa no PC (ex.: `C:\Programas\ControleRemoto\`).
   Use `ControleRemoto-arm64.exe` só se o PC for ARM (Snapdragon).
2. Abra. Na primeira vez:
   - o Windows pode avisar "editor desconhecido" (SmartScreen) → **Mais informações → Executar assim mesmo**;
   - o Firewall pergunta se libera a rede → marque **Redes privadas** e permita;
   - abre uma página para **criar a senha do controle** e depois mostra o QR code; o app passa a **iniciar com o Windows**.
3. Escaneie o QR com o celular (mesmo Wi-Fi) e digite a senha. No navegador do celular: **Adicionar à tela inicial**.

Clique esquerdo no ícone da bandeja mostra o QR de novo; clique direito abre o menu.

## O que tem

- **Controle**: D-pad com OK (setas/Enter), play/pause, volume, rolar página, Voltar (Esc), Alt+Tab, tela cheia.
- **Touchpad**: 1 dedo move, toque clica, 2 dedos rolam, toque com 2 dedos = botão direito, segurar = arrastar,
  faixa na borda direita para rolar com um dedo.
- **Teclado** (ícone no topo, funciona em qualquer aba): digitação ao vivo (acentos e emoji) e Ctrl/Alt/Shift/Win
  "grudentos": toque Ctrl e depois T = Ctrl+T.
- **Apps**: pesquisar/abrir endereço, atalhos com ícone da marca, controles de aba/zoom e janelas.
- **Energia**: desligar, reiniciar, suspender (segure para confirmar), bloquear, apagar a tela e
  **timer de sono** (desliga ou suspende em 15 min a 2 h).

## Personalizar atalhos

Bandeja → **Editar atalhos** abre `%APPDATA%\ControleRemoto\config.json`. Cada atalho tem `name` e `target`
(site, protocolo como `spotify:` ou programa como `C:\\...\\app.exe`, com `args` opcional).
O ícone da marca é escolhido pelo endereço; para forçar um, use `"icon"` (ex.: `"youtube"`, `"netflix"`, `"steam"`).
Salve e recarregue a página no celular, sem precisar reiniciar o app.

## Segurança

- **Senha do controle** (mín. 6 caracteres): criada na primeira vez que o app abre (use uma diferente da do Windows). Todo celular novo
  precisa dela uma vez; o QR code só tem o endereço do PC, então foto do QR não basta.
- Cada celular recebe uma chave própria. Em **Celulares e senha** (bandeja) dá para ver quais estão pareados,
  remover um (ele é desconectado na hora) ou trocar a senha.
- 5 senhas erradas bloqueiam aquele aparelho por 1 min, e o tempo dobra a cada nova rodada (até 30 min).
  Somando todo mundo, 20 erros em 10 min travam o pareamento por 10 min (celulares já pareados seguem funcionando).
- **Só a rede de casa**: o servidor recusa qualquer endereço que não seja da rede local, inclusive IPv6 público,
  mesmo que o roteador deixe passar. A regra de firewall (**Liberar no firewall**) também é limitada à sub-rede local.
- O `config.json` guarda só hashes (bcrypt da senha, SHA-256 das chaves), nunca a senha ou as chaves.
- Protegido contra sites maliciosos: o servidor só responde a IPs/localhost/nome do PC (bloqueia DNS rebinding)
  e só aceita comandos vindos da própria página do controle.
- A página de gerenciamento só abre no próprio PC. Funciona só na rede local; não exponha a porta 8765 na internet.
- O tráfego é HTTP sem criptografia: em Wi-Fi de casa com senha tudo bem; evite usar em rede aberta/pública.

## Problemas comuns

- **Celular não conecta**: bandeja → **Liberar no firewall**; em Configurações → Rede, deixe a rede como **Privada**.
- **Não controla uma janela de administrador** (Gerenciador de Tarefas, instaladores): o Windows bloqueia
  isso para programas comuns. Rode o `.exe` como administrador se precisar.
- **Ligar o PC pelo celular** não dá por aqui (com o PC desligado não há servidor). Use Wake-on-LAN
  com outro app ou prefira **Suspender** em vez de desligar.

## Desenvolver

Precisa de Go 1.22+ e Node + pnpm. Gera os executáveis de qualquer sistema:

```sh
./build.sh            # → dist/ControleRemoto.exe e dist/ControleRemoto-arm64.exe
```

No Mac/Linux, `cd server && go run .` roda em **modo simulação**: as ações aparecem no terminal em vez de mexer no PC.
Para mexer na interface com recarga automática: `cd web && pnpm dev` (com o servidor rodando).

Estrutura:

- `web/`: interface do celular (Vite + TypeScript + Tailwind v4). O build vai para `server/webdist`.
- `server/`: servidor Go (HTTP + WebSocket). `platform_windows.go` tem SendInput, energia, bandeja e início automático.

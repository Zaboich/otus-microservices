# Решение ДЗ к lesson 15

Сервис пользователей с RESTful CRUD по контракту [User Service 1.0.0](https://app.swaggerhub.com/apis/otus55/users/1.0.0).
Данные хранятся в PostgreSQL, который устанавливается Helm-чартом. Настройки приложения лежат в ConfigMap,
доступы к базе - в Secret, миграции применяет Job. Снаружи сервис доступен через Ingress по адресу
`http://arch.homework/api/v1/user/{userId}`.

Всё перечисленное целиком ставится одним автономным Helm-чартом, это задание со звёздочкой в конце документа.

Во всех командах контекст кластера задан явно: `--context minikube` у kubectl и `--kube-context minikube` у helm.
Так сделано потому, что текущий контекст в моём kubeconfig указывает на другой кластер. Если текущий контекст
уже minikube, эти флаги можно опустить.

## Состав
* [user-service-chart/](user-service-chart/) - автономный Helm-чарт: приложение, PostgreSQL (подчарт), Secret, миграции и Ingress
* [user-service/](user-service/) - сервис на Go: код, тесты, миграции, Dockerfile, Makefile  
* [user-service/api/openapi.yaml](user-service/api/openapi.yaml) - контракт API с теми кодами ответов, которые возвращает сервис  
* [k8s/](k8s/) - манифесты Kubernetes  
* [postgres/values.yaml](postgres/values.yaml) - values для чарта PostgreSQL 
* [otus-lesson15.postman_collection.json](otus-lesson15.postman_collection.json) - коллекция Postman, базовый URL `http://arch.homework`  
* [newman-run.txt](newman-run.txt) - вывод `newman run` по этой коллекции   

## Сервис

Go 1.27: `net/http` и `database/sql` с драйвером pgx v5. Кроме pgx внешних зависимостей нет.
Сервис слушает порт 8000 и ходит в PostgreSQL через пул соединений.

| Метод и путь                   | Ответ                                                                            |
| ---                            | ---                                                                              |
| `POST /api/v1/user`            | 201, тело - созданный пользователь с `id`, заголовок `Location`                  |
| `GET /api/v1/user/{userId}`    | 200 с пользователем, 404 если его нет                                            |
| `PUT /api/v1/user/{userId}`    | 200 с обновлённым пользователем, 404 если его нет                                |
| `DELETE /api/v1/user/{userId}` | 204, 404 если его нет                                                            |
| `GET /health`                  | 200 `{"status": "OK"}`, liveness проба                                           |
| `GET /ready`                   | 200, если база доступна и таблица `users` существует, иначе 503; readiness проба |

Решения там, где swagger их не задаёт:

* В спецификации у `POST` описан только ответ `default`. Сервис отвечает 201 и возвращает созданного пользователя с присвоенным `id`.
* Все ошибки идут по схеме Error: `{"code": ..., "message": ...}`.
  * 400 - битый JSON, неизвестное поле, невалидное значение поля, нечисловой `userId`;
  * 404 - пользователь не найден;
  * 405 - метод не поддерживается, с заголовком `Allow`;
  * 409 - `username` уже занят, на колонке уникальное ограничение;
  * 500 - внутренняя ошибка, причина остаётся в логе.
* `username` обязателен при создании и не длиннее 256 символов. Остальные поля необязательны, как и в схеме User;
  `email` и `phone` проверяются, если переданы.
* В `PUT` поле `username` можно не передавать, тогда имя пользователя не меняется. В примере `PUT` самой
  спецификации его как раз нет.
* Неизвестное поле в теле - ошибка 400, чтобы опечатка вроде `first_name` не проходила молча.
* Операции списка в спецификации нет, поэтому её нет и в сервисе.

Readiness проверяет не только связь с базой, но и наличие таблицы `users`: пока миграции не применены,
под не получает трафик.

## Образ docker
Multi-stage сборка: `golang:1.27-alpine` -> `alpine:3.24.2`. 
Образ 25.9 МБ, процесс работает от пользователя `app` (uid 10001), файловая система только для чтения.

В образе лежат два бинарника: сам сервис и CLI [golang-migrate](https://github.com/golang-migrate/migrate) v4.20.1,
собранный только с драйвером PostgreSQL. Рядом каталог `migrations` с SQL-файлами. Job миграций запускает
`migrate` из этого же образа, поэтому миграции всегда едут вместе с версией сервиса.

```shell
make -C user-service image
minikube image load zaboich/user-service:amd64
```

`make image` выполняет `docker buildx build --platform linux/amd64 -t zaboich/user-service:amd64 --load .`

Образ в Docker Hub не публиковался: он загружен в minikube напрямую, поэтому в манифестах стоит
`imagePullPolicy: IfNotPresent`. Чтобы проверить через Docker Hub, как в lesson 12, достаточно выполнить
`docker push zaboich/user-service:amd64`: манифесты уже ссылаются на `zaboich/user-service:amd64`.

## Тесты сервиса

```shell
make -C user-service vet
make -C user-service test-integration
```

Go на хосте не установлен, поэтому Makefile запускает утилиты Go в контейнере `golang:1.27-alpine`.
Цель `test-integration` поднимает временный `postgres:17-alpine`, применяет к нему миграции из каталога
`migrations` и прогоняет юнит-тесты API вместе с интеграционными тестами хранилища:

```
?   	user-service/cmd/user-service	[no test files]
ok  	user-service/internal/config	0.004s
ok  	user-service/internal/httpapi	0.028s
ok  	user-service/internal/storage	0.072s
```

## Подготовка стенда

Minikube и контроллер ingress - как в lesson 12:

```shell
minikube start --driver=docker
helm repo add ingress-nginx https://kubernetes.github.io/ingress-nginx/
helm repo update
helm install nginx ingress-nginx/ingress-nginx -n ingress-nginx --create-namespace --set controller.hostPort.enabled=true --set controller.service.type=NodePort
```

В `/etc/hosts` адрес minikube сопоставлен с именем `arch.homework`: `192.168.49.2  arch.homework`.

## Установка базы данных

Пароли чарт берёт из существующего Secret, поэтому namespace, ConfigMap и Secret нужно создать до установки чарта:

```shell
kubectl --context minikube apply -f k8s/00-namespace.yaml -f k8s/10-configmap.yaml -f k8s/10-secret.yaml

helm --kube-context minikube install postgres oci://registry-1.docker.io/bitnamicharts/postgresql --version 18.12.34 -n otus-microservices-15 -f postgres/values.yaml

kubectl --context minikube -n otus-microservices-15 rollout status statefulset/postgres-postgresql --timeout=240s
```

В [postgres/values.yaml](postgres/values.yaml):

* `architecture: standalone` - один экземпляр без репликации;
* `auth.username: app` и `auth.database: users` - пользователь и база для сервиса;
* `auth.existingSecret: user-service-db-credentials` - пароли берутся из Secret, в values их нет;
* `primary.persistence.size: 1Gi` и ресурсы под учебный стенд;
* `image.digest` - у образа `bitnami/postgresql` нет семантических тегов, чарт по умолчанию ставит `latest`.
  Зафиксирован digest образа PostgreSQL 18.7.0, чтобы установка была воспроизводимой.

Получается PostgreSQL 18.7 с сервисом `postgres-postgresql:5432`, пользователь `app`, база `users`.

## Применение первоначальных миграций

```shell
kubectl --context minikube apply -f k8s/20-migrate-job.yaml
kubectl --context minikube -n otus-microservices-15 wait --for=condition=complete job/user-service-migrate --timeout=180s
kubectl --context minikube -n otus-microservices-15 logs job/user-service-migrate
```

```
job.batch/user-service-migrate condition met
2026/12/15 12:14:24 Start buffering 1/u create_users
2026/12/15 12:14:24 Read and execute 1/u create_users
2026/12/15 12:14:24 Finished 1/u create_users (read 2.129637ms, ran 4.438455ms)
2026/12/15 12:14:24 Finished after 8.011398ms
2026/12/15 12:14:24 Closing source and database
```

Миграция `000001_create_users` создаёт таблицу `users`. `migrate` ведёт учёт версий в таблице
`schema_migrations`, поэтому повторный запуск безопасен: в логе будет `no change`.
Законченный Job повторно не выполняется, так что для нового запуска его нужно сначала удалить:
`kubectl --context minikube -n otus-microservices-15 delete job user-service-migrate`.

## Запуск приложения

Одна команда применяет манифесты в нужном порядке. Порядок задают числовые префиксы имён файлов,
kubectl обходит каталог по алфавиту:

```shell
kubectl --context minikube apply -f k8s/
kubectl --context minikube -n otus-microservices-15 rollout status deployment/user-service-deployment --timeout=120s
```

```
namespace/otus-microservices-15 unchanged
configmap/user-service-config unchanged
secret/user-service-db-credentials configured
job.batch/user-service-migrate created
deployment.apps/user-service-deployment created
ingress.networking.k8s/user-service-ingress created
service/user-service-svc created
deployment "user-service-deployment" successfully rolled out
```

Job миграций и Deployment создаются одной командой и стартуют параллельно. Это безопасно: readiness
возвращает 503, пока таблицы `users` нет, и трафик идёт только к подам, для которых миграции уже применены.

## Подготовлены манифесты

* [00-namespace.yaml](k8s/00-namespace.yaml) - namespace `otus-microservices-15`.
* [10-configmap.yaml](k8s/10-configmap.yaml) - ConfigMap `user-service-config`: порт, уровень логирования,
  адрес базы данных, имя базы и имя пользователя. Подключается к Deployment через `envFrom`.
* [10-secret.yaml](k8s/10-secret.yaml) - Secret `user-service-db-credentials` с ключами `postgres-password`
  и `password`. Его используют чарт PostgreSQL, Deployment и Job миграций. Значения учебные и годятся
  только для локального minikube: в реальном окружении Secret с паролями в git не хранят, для этого есть
  External Secrets, Sealed Secrets или SOPS.
* [20-migrate-job.yaml](k8s/20-migrate-job.yaml) - Job `user-service-migrate`: запускает `migrate up` из образа
  сервиса. Пароль передаётся переменной окружения `PGPASSWORD` и не попадает в строку запуска процесса.
* [30-deployment.yaml](k8s/30-deployment.yaml) - Deployment `user-service-deployment`: 2 реплики, liveness `/health`,
  readiness `/ready`, requests и limits, запуск не от root с файловой системой только для чтения.
* [30-service.yaml](k8s/30-service.yaml) - ClusterIP `user-service-svc`, порт 80 -> 8000.
* [30-ingress.yaml](k8s/30-ingress.yaml) - Ingress `user-service-ingress` с host `arch.homework` и путём `/api/v1`.
  Rewrite не нужен: сервис сам обслуживает этот префикс.

Правило `/` из lesson 12 остаётся в namespace `otus-microservices-12`. Путь `/api/v1` конкретнее и с ним
не пересекается, оба сервиса работают на одном хосте.

## Тестирование

Несколько запросов curl через Ingress:

```shell
curl -i -X POST -H 'Content-Type: application/json' \
  -d '{"username":"johndoe589","firstName":"John","lastName":"Doe","email":"bestjohn@doe.com","phone":"+71002003040"}' \
  http://arch.homework/api/v1/user
curl -i http://arch.homework/api/v1/user/1
curl -i -X PUT -H 'Content-Type: application/json' \
  -d '{"firstName":"Julie","lastName":"Doe","email":"bestjohn@doe.com","phone":"+71004242424"}' \
  http://arch.homework/api/v1/user/1
curl -i -X DELETE http://arch.homework/api/v1/user/1
curl -i http://arch.homework/api/v1/user/1
```

```
HTTP/1.1 201 Created
Location: /api/v1/user/1
{"id":1,"username":"johndoe589","firstName":"John","lastName":"Doe","email":"bestjohn@doe.com","phone":"+71002003040"}

HTTP/1.1 200 OK
{"id":1,"username":"johndoe589","firstName":"John","lastName":"Doe","email":"bestjohn@doe.com","phone":"+71002003040"}

HTTP/1.1 200 OK
{"id":1,"username":"johndoe589","firstName":"Julie","lastName":"Doe","email":"bestjohn@doe.com","phone":"+71004242424"}

HTTP/1.1 204 No Content

HTTP/1.1 404 Not Found
{"code":404,"message":"user not found"}
```

Коллекция Postman: [otus-lesson15.postman_collection.json](otus-lesson15.postman_collection.json).
Переменная `baseUrl` равна `http://arch.homework`. Коллекция проходит сценарий создание -> получение ->
изменение -> получение -> удаление -> получение (404) и проверяет ошибки: повторный `username`, невалидный
`email`, битый JSON, нечисловой `userId`, неизвестный путь. Запуск:

```shell
docker run --rm --network host -v "$PWD":/etc/newman:Z docker.io/postman/newman:6-alpine run otus-lesson15.postman_collection.json
```

Полный вывод - в [newman-run.txt](newman-run.txt), итог:

```
│              iterations │                1 │               0 │
│                requests │               13 │               0 │
│            test-scripts │               11 │               0 │
│      prerequest-scripts │                1 │               0 │
│              assertions │               24 │               0 │
```

Коллекция lesson 12 на том же хосте после установки этого ДЗ тоже проходит: `GET /health`,
`GET /otusapp/test/health` и оба 404 отвечают как раньше.

## Задание со звёздочкой: автономный Helm-чарт

[user-service-chart/](user-service-chart/) ставит всё задание одной командой: 
* PostgreSQL, 
* Secret с паролями, 
* ConfigMap, 
* миграции, 
* приложение
* Ingress. 
Предварительно применять манифесты из `k8s/` не нужно. Каталог `k8s/`
выше остаётся основным решением, а чарт собирает те же объекты в один релиз.

```
user-service-chart/
  Chart.yaml                      зависимость от подчарта postgresql
  Chart.lock                      версия и контрольная сумма зависимости
  values.yaml
  charts/
    postgresql-18.12.34.tgz        подчарт Bitnami, лежит в репозитории
  templates/
    _helpers.tpl
    configmap.yaml
    deployment.yaml
    ingress.yaml
    migrate-job.yaml
    NOTES.txt
    secret.yaml
    service.yaml
    tests/
      test-connection.yaml         helm test
```

### Установка

```shell
helm lint user-service-chart

helm --kube-context minikube install user-service ./user-service-chart -n otus-microservices-15 --create-namespace \
    --set dbCredentials.adminPassword=654321 --set dbCredentials.userPassword=123456
    
helm --kube-context minikube install user-service ./user-service-chart -n otus-microservices-15 --create-namespace --wait --timeout 5m
kubectl --context minikube -n otus-microservices-15 get pods,jobs
kubectl --context minikube -n otus-microservices-15 logs job/user-service-migrate-1
helm --kube-context minikube -n otus-microservices-15 test user-service
```

```
NAME: user-service
LAST DEPLOYED: Wed Dec 16 00:23:18 2026
NAMESPACE: otus-microservices-15
STATUS: deployed
REVISION: 1
```

```
NAME                                READY   STATUS      RESTARTS   AGE
pod/postgres-postgresql-0           1/1     Running     0          18s
pod/user-service-5b5494c84f-bc7jc   1/1     Running     0          18s
pod/user-service-5b5494c84f-rnjr5   1/1     Running     0          18s
pod/user-service-migrate-1-c62lg   0/1     Completed   0          18s

NAME                               STATUS     COMPLETIONS   DURATION   AGE
job.batch/user-service-migrate-1   Complete   1/1           18s        18s
```

```
2026/12/15 21:23:35 Start buffering 1/u create_users
2026/12/15 21:23:35 Read and execute 1/u create_users
2026/12/15 21:23:35 Finished 1/u create_users (read 3.727309ms, ran 20.140641ms)
2026/12/15 21:23:35 Finished after 25.45513ms
2026/12/15 21:23:35 Closing source and database
```

```
TEST SUITE:     user-service-test-connection
Last Started:   Wed Dec 16 00:23:38 2026
Last Completed: Wed Dec 16 00:23:41 2026
Phase:          Succeeded
```

От пустого namespace до готового сервиса проходит около 17 секунд, из них примерно 15 занимает запуск PostgreSQL.
Коллекция Postman на стенде из чарта проходит с тем же результатом: 13 запросов, 24 проверки, 0 провалов.

Сразу после возврата `helm install --wait` ingress-nginx ещё до секунды может отвечать 503: Helm дождался готовности
подов, а контроллер обновляет их список с небольшой задержкой.

### Как устроен чарт

* **PostgreSQL** приходит подчартом [bitnami/postgresql](https://github.com/bitnami/charts/tree/main/bitnami/postgresql)
  18.12.34 (PostgreSQL 18.7.0). Его настройки в `values.yaml` те же, что в [postgres/values.yaml](postgres/values.yaml):
  standalone, digest образа, пользователь `app`, база `users`, PVC 1Gi. Зависимость зафиксирована в `Chart.lock`,
  архив подчарта лежит в `charts/`. После изменения `Chart.yaml` зависимости пересобираются командой
  `helm dependency build user-service-chart`.
* **Secret с паролями** создаёт сам чарт, [templates/secret.yaml](user-service-chart/templates/secret.yaml):
  ключи `postgres-password` (администратор) и `password` (пользователь приложения). Пароли генерируются при
  установке, в values и в git их нет. Подчарт получает этот Secret через `postgresql.auth.existingSecret`, а шаблон
  проверяет, что имя в values совпадает с именем создаваемого Secret.
  Свои пароли задают при первой установке:

  ```shell
  helm --kube-context minikube install user-service ./user-service-chart -n otus-microservices-15 --create-namespace \
    --set dbCredentials.adminPassword=... --set dbCredentials.userPassword=...
  ```

* **ConfigMap** берёт адрес базы, порт, имя базы и пользователя из значений подчарта, поэтому они заданы один раз
  и не расходятся с базой.
* **Миграции** применяет обычный Job `user-service-migrate-<номер ревизии>`, а не хук Helm. База ставится вместе
  с релизом, поэтому хук `pre-install` не смог бы к ней подключиться. Хук `post-install` с флагом `--wait` тоже
  не годится: Helm ждёт готовности приложения, а приложение не готово, пока нет миграций. Job создаётся вместе
  с остальными ресурсами, его init-контейнер ждёт подключения к базе, затем запускается `migrate up`. Номер ревизии
  в имени нужен потому, что шаблон завершённого Job неизменяем. Законченный Job удаляется через 10 минут.
* **Приложение** ждёт базу в таком же init-контейнере: без него поды падали бы в CrashLoopBackOff, пока
  PostgreSQL запускается. Readiness, как и в манифестах, проверяет наличие таблицы `users`, так что трафик идёт
  к подам только после миграций.
* Селектор Service требует метку `app.kubernetes.io/component: api`, которая есть только у подов Deployment.
  Без неё в Service попадали бы поды Job-а миграций и `helm test`, а у них нет сервера на этом порту.
* В Deployment есть аннотация `checksum/config` с суммой ConfigMap: при изменении настроек поды пересоздаются сами.
* `helm test` запускает под из образа сервиса и проверяет `/ready` через Service.

Имена объектов не зависят от имени релиза (`fullnameOverride: user-service`), поэтому в одном namespace ставится
только один экземпляр чарта.

### Пароли и данные переживают удаление релиза

После `helm uninstall` в namespace остаются PVC `data-postgres-postgresql-0`, который Kubernetes сохраняет после
удаления StatefulSet, и Secret `user-service-db-credentials`, помеченный `helm.sh/resource-policy: keep`.
Повторная установка подключается к той же базе: пароль в ней не меняется, пользователи остаются.

```shell
helm --kube-context minikube uninstall user-service -n otus-microservices-15
kubectl --context minikube -n otus-microservices-15 get pvc,secret
helm --kube-context minikube install user-service ./user-service-chart -n otus-microservices-15 --wait --timeout 5m
```

```
NAME                                               STATUS   VOLUME                                     CAPACITY   ACCESS MODES   STORAGECLASS   VOLUMEATTRIBUTESCLASS   AGE
persistentvolumeclaim/data-postgres-postgresql-0   Bound    pvc-a1c267b3-30b0-4b36-8fdb-ad66f842b3a6   1Gi        RWO            standard       <unset>                 2m59s

NAME                                 TYPE     DATA   AGE
secret/user-service-db-credentials   Opaque   2      2m59s
```

Сохранённый Secret здесь обязателен. Без него чарт сгенерировал бы новый пароль, а база на диске инициализирована
старым, и приложение получило бы `password authentication failed for user "app"`.

Пароль из `dbCredentials` имеет силу только при первой установке. Если Secret уже есть, а значение в values другое,
установка останавливается до применения изменений, потому что база инициализирована прежним паролем:

```
Error: UPGRADE FAILED: execution error at (user-service/templates/secret.yaml:28:8): dbCredentials.userPassword differs from the password in the existing Secret user-service-db-credentials: the database was initialized with the stored one, change it in the database and in the Secret instead
```

Пароль установленной базы меняют в таком порядке (на стенде проверен для роли `app`):

1. В самой базе выполнить `ALTER ROLE app WITH PASSWORD '...'`, для администратора - то же для роли `postgres`,
   например через `psql` в поде `postgres-postgresql-0`.
2. Записать те же значения в ключи `password` и `postgres-password` Secret `user-service-db-credentials`.
3. Перезапустить поды приложения: `kubectl --context minikube -n otus-microservices-15 rollout restart deployment/user-service`.
   Поды получают пароль переменной окружения и читают его только при создании.

После этого приложение отвечает, `helm test` и `helm upgrade` проходят. Встроенный в подчарт Job смены паролей
(`passwordUpdateJob`) здесь не подходит: он хук `pre-upgrade` и читает новый пароль из `auth.existingSecret` в тот
момент, когда Secret ещё содержит старый.

### Обновление и откат

```shell
helm --kube-context minikube upgrade user-service ./user-service-chart -n otus-microservices-15 --set replicaCount=3 --wait --timeout 5m
kubectl --context minikube -n otus-microservices-15 get deploy,jobs
helm --kube-context minikube -n otus-microservices-15 history user-service
helm --kube-context minikube rollback user-service 1 -n otus-microservices-15 --wait
```

```
NAME                           READY   UP-TO-DATE   AVAILABLE   AGE
deployment.apps/user-service   3/3     3            3           27s

NAME                               STATUS     COMPLETIONS   DURATION   AGE
job.batch/user-service-migrate-2   Complete   1/1           6s         6s
```

```
REVISION  UPDATED                 STATUS      CHART              APP VERSION  DESCRIPTION
1         Wed Dec 16 00:23:48 2026 superseded  user-service-0.2.0  1.0.0       Install complete
2         Wed Dec 16 00:24:09 2026 superseded  user-service-0.2.0  1.0.0       Upgrade complete
3         Wed Dec 16 00:24:17 2026 deployed    user-service-0.2.0  1.0.0       Rollback to 1
```

При upgrade создаётся Job миграций новой ревизии, а Job прежней удаляется. Миграции выполняются при каждом upgrade
и rollback: применённые версии пропускаются, в логе `no change`. После rollback снова 2 реплики. Пароль в Secret
на этих операциях не меняется.

### Ограничения

* Поставить чарт поверх стенда на манифестах в том же namespace нельзя: объекты называются так же, а StatefulSet
  базы принадлежит другому релизу. Helm отказывается, ничего не меняя:

  ```
  Error: INSTALLATION FAILED: Unable to continue with install: NetworkPolicy "postgres-postgresql" in namespace "otus-microservices-15" exists and cannot be imported into the current release: invalid ownership metadata; annotation validation error: key "meta.helm.sh/release-name" must equal "user-service": current value is "postgres"
  ```

  То же со стендом на предыдущей версии чарта 0.1.0, где база ставилась отдельным релизом: и `helm upgrade`, и
  установка нового чарта после `helm uninstall` старого падают с этой ошибкой (`Unable to continue with update`
  и `install` соответственно), прежний стенд продолжает работать.

  Перед установкой чарта удалите namespace прежнего стенда. В обратную сторону так же: пароли из
  `k8s/10-secret.yaml` не совпадут с паролями, которыми базу инициализировал чарт.
* Upgrade, который приносит новую миграцию, запускает Job и новые поды одновременно. Readiness проверяет только
  наличие таблицы `users`, поэтому на короткое время новый код может получить трафик до применения миграции.
  Это закрывается проверкой версии миграций в `/ready`.
* `helm template` не обращается к кластеру, поэтому в выводе у Secret случайные пароли, а не те, что в кластере.
  Значения из кластера подставляет `--dry-run=server`.
* Второй стенд из чарта в том же кластере ставится в другой namespace с `--set ingress.enabled=false`: путь `/api/v1`
  на `arch.homework` уже занят первым.

### Удаление стенда из чарта

`helm uninstall` оставляет Secret и PVC. Удалить всё вместе с данными:

```shell
helm --kube-context minikube uninstall user-service -n otus-microservices-15
kubectl --context minikube delete namespace otus-microservices-15
```

## Удаление

Как удаляется стенд из Helm-чарта, написано в разделе со звёздочкой.

Удалить всё, включая базу данных и её данные: вместе с namespace удаляется PVC.

```shell
helm --kube-context minikube uninstall postgres -n otus-microservices-15
kubectl --context minikube delete -f k8s/
```

Удалить только приложение, оставив базу данных:

```shell
kubectl --context minikube delete -f k8s/20-migrate-job.yaml -f k8s/30-deployment.yaml -f k8s/30-service.yaml -f k8s/30-ingress.yaml
```

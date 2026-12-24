# SOARCA settings for the OpenBao test setup in this folder. Load them before
# starting SOARCA from the repository root:
#
#   set -a; . deployments/docker/testing/openbao-test/soarca-env.sh; set +a
#   ./build/soarca
SECRET_BACKEND=openbao
OPENBAO_ADDR=http://localhost:8200
OPENBAO_MOUNT=kv
OPENBAO_PREFIX=soarca
OPENBAO_AUTH_METHOD=approle
OPENBAO_ROLE_ID=soarca-test-role
OPENBAO_SECRET_ID_FILE=deployments/docker/testing/openbao-test/test-secret-id
